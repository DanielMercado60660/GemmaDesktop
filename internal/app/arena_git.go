package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"gemmadesktop.local/app/internal/execution"
	"gemmadesktop.local/app/internal/workspace"
)

const arenaPatchLimit = 512 << 10

// Arena Git never consults user/global configuration or runs repository
// hooks. Source probes avoid optional index locks and external clean filters.
func arenaGit(ctx context.Context, dir, input string, args ...string) (string, error) {
	flags := []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "core.autocrlf=false", "-c", "core.fileMode=true", "-c", "gc.auto=0", "-c", "maintenance.auto=false"}
	cmd := exec.CommandContext(ctx, execution.GitExecutable(), append(flags, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + execution.SafePATH, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ATTR_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL="}
	cmd.Stdin = strings.NewReader(input)
	stdout := &execution.BoundedBuffer{Limit: arenaPatchLimit}
	stderr := &execution.BoundedBuffer{Limit: 4096}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		detail, _ := stderr.Snapshot()
		return "", fmt.Errorf("Arena Git %s: %w %s", args[0], err, strings.TrimSpace(detail))
	}
	output, truncated := stdout.Snapshot()
	if truncated || !utf8.ValidString(output) {
		return "", errors.New("Arena Git output exceeds 512 KiB or is not valid UTF-8")
	}
	return output, nil
}

func arenaCleanSource(ctx context.Context, dir string) (string, error) {
	top, err := arenaGit(ctx, dir, "", "rev-parse", "--show-toplevel")
	if err != nil || filepath.Clean(strings.TrimSpace(top)) != dir {
		return "", errors.New("Arena requires the root of a committed Git workspace")
	}
	if _, err := arenaGit(ctx, dir, "", "config", "--get-regexp", `^filter\.`); err == nil {
		return "", errors.New("Arena does not run Git clean or smudge filters from the source repository")
	} else {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return "", err
		}
	}
	commit, err := arenaGit(ctx, dir, "", "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	stage, err := arenaGit(ctx, dir, "", "ls-files", "--stage", "-z")
	if err != nil {
		return "", err
	}
	for entry := range strings.SplitSeq(stage, "\x00") {
		if strings.HasPrefix(entry, "160000 ") {
			return "", errors.New("Arena requires a workspace without Git submodules")
		}
	}
	status, err := arenaGit(ctx, dir, "", "status", "--porcelain=v1", "--untracked-files=all", "--ignore-submodules=all", "-z")
	if err != nil {
		return "", err
	}
	if status != "" {
		return "", errors.New("Arena requires a clean Git workspace. Commit or set aside local changes first")
	}
	return strings.TrimSpace(commit), nil
}

func arenaCheckLocation(source, dataDir string) error {
	relative, err := filepath.Rel(source, dataDir)
	if err != nil {
		return err
	}
	if relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return errors.New("Choose an Arena workspace separate from the application data directory")
	}
	return nil
}

func arenaInitGit(ctx context.Context, input string) error {
	if _, err := arenaGit(ctx, input, "", "init", "--quiet", "--template="); err != nil {
		return err
	}
	info := filepath.Join(input, ".git", "info")
	if err := os.MkdirAll(info, 0700); err != nil {
		return err
	}
	// The private Git database must record precisely the bytes captured by
	// ScanCommandTree, including when the source defines attributes.
	attributes := []byte("* !text !filter !working-tree-encoding !ident !eol !diff !crlf\n")
	if err := os.WriteFile(filepath.Join(info, "attributes"), attributes, 0600); err != nil {
		return err
	}
	if _, err := arenaGit(ctx, input, "", "add", "--all", "--force"); err != nil {
		return err
	}
	_, err := arenaGit(ctx, input, "", "-c", "user.name=Gemma Desktop", "-c", "user.email=arena@localhost", "commit", "--quiet", "--allow-empty", "-m", "Arena frozen input")
	return err
}

func arenaWorktreePatch(ctx context.Context, path string) (string, error) {
	if _, err := arenaGit(ctx, path, "", "add", "--all", "--force"); err != nil {
		return "", err
	}
	return arenaGit(ctx, path, "", "diff", "--cached", "--binary", "--full-index", "--no-ext-diff", "--no-textconv", "--no-renames", "HEAD", "--")
}

func arenaFileDigest(source workspace.CommandManifest) string {
	files := map[string]workspace.ManifestEntry{}
	for name, entry := range source.Files {
		if !entry.Directory {
			entry.Mode &= 0100 // Git tracks only the executable bit.
			files[name] = entry
		}
	}
	return contentDigest(files)
}
