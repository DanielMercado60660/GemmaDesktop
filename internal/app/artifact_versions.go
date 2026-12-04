package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"gemmadesktop.local/app/internal/store"
	"gemmadesktop.local/app/internal/workspace"
)

const artifactRevisionSource = "artifact_revision"

// ArtifactSaveDialog is supplied by the desktop host. A renderer can request
// an export by artifact ID, while the host owns destination selection and consent.
type ArtifactSaveDialog struct {
	Choose         func(suggestedName string) (path string, err error)
	ConfirmReplace func(ctx context.Context, path string) (bool, error)
}

func markdownExtension(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".md" || ext == ".markdown"
}

func storedMarkdown(artifact Doc) (string, bool) {
	content, exists := artifact["after"].(string)
	if !exists || (content == "" && str(artifact, "before") == "" && number(artifact, "size", 0) > 0) {
		return "", false
	}
	mediaType, _, _ := strings.Cut(str(artifact, "mediaType"), ";")
	return content, mediaType == "text/markdown" || mediaType == "text/plain" && markdownExtension(str(artifact, "name"))
}

func (c *Core) reviseArtifact(ctx context.Context, p Doc) (Doc, error) {
	parentID, err := required(p, "id")
	if err != nil {
		return nil, err
	}
	content, ok := p["content"].(string)
	if !ok || len(content) > maxAssistantArtifactSize || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return nil, errors.New("A revision must contain UTF-8 Markdown of up to 128 KiB")
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	parent, err := c.Store.Get("artifact", parentID)
	if err != nil {
		return nil, err
	}
	before, ok := storedMarkdown(parent)
	if !ok {
		return nil, errors.New("This artifact has no stored Markdown to revise")
	}
	if content == before {
		return nil, errors.New("Change the Markdown before saving a revision")
	}
	workspaceID := str(parent, "workspaceId")
	if _, err := c.Store.Get("workspace", workspaceID); err != nil {
		return nil, err
	}
	sessionID := str(parent, "sessionId")
	if runID := str(parent, "runId"); runID != "" {
		run, err := c.Store.Get("run", runID)
		if err != nil {
			return nil, err
		}
		if str(run, "workspaceId") != workspaceID || (sessionID != "" && sessionID != str(run, "sessionId")) {
			return nil, errors.New("Artifact workspace or conversation no longer matches its run")
		}
		sessionID = str(run, "sessionId")
	}
	if sessionID != "" {
		session, err := c.Store.Get("session", sessionID)
		if err != nil {
			return nil, err
		}
		if str(session, "workspaceId") != workspaceID {
			return nil, errors.New("Artifact workspace does not match its conversation")
		}
	}
	rootID := str(parent, "rootArtifactId")
	if rootID == "" {
		rootID = parentID
	}
	// An identical retry from the same parent resolves to the same saved bytes.
	id := "artifact-revision:" + workspace.Hash([]byte(parentID+"\x00"+content))
	revision := Doc{
		"id": id, "workspaceId": workspaceID, "name": str(parent, "name"),
		"source": artifactRevisionSource, "rootArtifactId": rootID, "parentArtifactId": parentID,
		"mediaType": "text/markdown", "immutable": true, "after": content, "size": len(content), "createdAt": store.Now(),
	}
	if sessionID != "" {
		revision["sessionId"] = sessionID
	}
	if err := c.Store.CreateOnce("artifact", id, revision); err != nil {
		prior, readErr := c.Store.Get("artifact", id)
		if readErr == nil && str(prior, "parentArtifactId") == parentID && str(prior, "after") == content {
			return prior, nil
		}
		return nil, err
	}
	c.publishLiveEvent(LiveEvent{Type: "artifact_created"})
	return revision, nil
}

func (c *Core) exportArtifactMarkdown(ctx context.Context, p Doc) (Doc, error) {
	id, err := required(p, "id")
	if err != nil {
		return nil, err
	}
	artifact, err := c.Store.Get("artifact", id)
	if err != nil {
		return nil, err
	}
	content, ok := storedMarkdown(artifact)
	if !ok {
		return nil, errors.New("This artifact has no stored Markdown to export")
	}
	dialog := c.SaveMarkdown
	if dialog.Choose == nil {
		return nil, errors.New("Open the native Gemma Desktop app to save a Markdown file")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := filepath.Base(str(artifact, "name"))
	if !markdownExtension(name) {
		name = assistantArtifactName(name)
	}
	path, err := dialog.Choose(name)
	if err != nil {
		return nil, err
	}
	if path == "" {
		return Doc{"cancelled": true}, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(path) || !markdownExtension(path) {
		return nil, errors.New("Choose a destination ending in .md or .markdown")
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	destination := filepath.Base(path)
	previous, err := root.Lstat(destination)
	if err == nil {
		if !previous.Mode().IsRegular() {
			return nil, errors.New("Choose a new filename to avoid replacing a link or non-file item")
		}
		if dialog.ConfirmReplace == nil {
			return nil, errors.New("That file already exists. Choose a new filename")
		}
		confirmed, err := dialog.ConfirmReplace(ctx, path)
		if err != nil {
			return nil, err
		}
		if !confirmed {
			return Doc{"cancelled": true}, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := writeMarkdownExport(ctx, root, destination, content, previous); err != nil {
		return nil, err
	}
	return Doc{"path": path, "size": len(content)}, nil
}

func writeMarkdownExport(ctx context.Context, root *os.Root, name, content string, previous os.FileInfo) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tmp := ".gemma-export-" + store.ID()
	file, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	if previous != nil {
		err = file.Chmod(previous.Mode().Perm())
	}
	if err == nil {
		_, err = io.WriteString(file, content)
	}
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close(), ctx.Err()); err != nil {
		return err
	}
	if previous == nil {
		if err := root.Link(tmp, name); errors.Is(err, os.ErrExist) {
			return errors.New("The destination appeared during export. Choose it again to confirm replacement")
		} else {
			return err
		}
	}
	current, err := root.Lstat(name)
	if err != nil || !os.SameFile(previous, current) || previous.Mode() != current.Mode() || previous.Size() != current.Size() || !previous.ModTime().Equal(current.ModTime()) {
		return errors.New("The destination changed after the replacement prompt. Choose it again")
	}
	return root.Rename(tmp, name)
}
