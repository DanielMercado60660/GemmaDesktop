package app

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"gemmadesktop.local/app/internal/store"
)

const (
	assistantArtifactSource  = "assistant_message"
	maxAssistantArtifactSize = 128 << 10
)

func (c *Core) saveMessageArtifact(ctx context.Context, p Doc) (Doc, error) {
	sessionID, err := required(p, "sessionId")
	if err != nil {
		return nil, err
	}
	messageID, err := required(p, "messageId")
	if err != nil {
		return nil, err
	}

	// Coordinate with session and workspace removal until the artifact exists.
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	session, err := c.Store.Get("session", sessionID)
	if err != nil {
		return nil, err
	}
	workspaceID := str(session, "workspaceId")
	if _, err := c.Store.Get("workspace", workspaceID); err != nil {
		return nil, err
	}
	message, err := c.Store.Get("message", messageID)
	if err != nil {
		return nil, err
	}
	if str(message, "sessionId") != sessionID || str(message, "role") != "assistant" || message["incomplete"] == true {
		return nil, errors.New("Choose a completed assistant message from this conversation")
	}
	content := str(message, "content")
	if len(content) > maxAssistantArtifactSize {
		return nil, errors.New("The response exceeds the 128 KiB artifact limit")
	}
	if strings.TrimSpace(content) == "" || strings.ContainsRune(content, 0) {
		return nil, errors.New("The response has no savable text")
	}

	id := "assistant-message:" + messageID
	artifact := Doc{
		"id": id, "sessionId": sessionID, "workspaceId": workspaceID,
		"source": assistantArtifactSource, "sourceMessageId": messageID,
		"name": assistantArtifactName(content), "mediaType": "text/markdown", "immutable": true,
		"after": content, "size": len(content), "createdAt": store.Now(),
	}
	runID := str(message, "runId")
	if runID != "" {
		run, err := c.Store.Get("run", runID)
		if err != nil {
			return nil, err
		}
		if str(run, "sessionId") != sessionID || str(run, "workspaceId") != workspaceID || str(run, "status") != "completed" || run["incomplete"] == true {
			return nil, errors.New("The message's run has not completed in this conversation")
		}
		artifact["runId"] = runID
	}
	if err := c.Store.CreateOnce("artifact", id, artifact); err != nil {
		prior, lookupErr := c.Store.Get("artifact", id)
		if lookupErr == nil && str(prior, "source") == assistantArtifactSource && str(prior, "sourceMessageId") == messageID && str(prior, "sessionId") == sessionID && str(prior, "workspaceId") == workspaceID {
			return prior, nil
		}
		return nil, err
	}
	c.publishLiveEvent(LiveEvent{Type: "artifact_created", RunID: runID})
	return artifact, nil
}

func assistantArtifactName(content string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(content), "\n")
	line = strings.TrimLeft(line, "#> -`*\t")
	line = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("/\\:*?\"<>|", r) {
			return ' '
		}
		return r
	}, line)
	title := []rune(strings.Join(strings.Fields(line), " "))
	if len(title) > 64 {
		title = title[:64]
	}
	name := strings.Trim(string(title), " .")
	if name == "" {
		name = "Assistant response"
	}
	return name + ".md"
}
