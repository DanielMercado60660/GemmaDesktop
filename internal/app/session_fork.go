package app

import (
	"context"
	"errors"
	"strings"

	"gemmadesktop.local/app/internal/store"
)

func (c *Core) forkSession(ctx context.Context, p Doc) (any, error) {
	parentID, err := required(p, "sessionId")
	if err != nil {
		return nil, err
	}
	messageID, err := required(p, "messageId")
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	parent, err := c.Store.Get("session", parentID)
	if err != nil {
		return nil, err
	}
	workspaceID := str(parent, "workspaceId")
	if _, err := c.Store.Get("workspace", workspaceID); err != nil {
		return nil, err
	}
	point, err := c.Store.Get("message", messageID)
	if err != nil {
		return nil, err
	}
	if str(point, "sessionId") != parentID || str(point, "role") != "assistant" || point["incomplete"] == true {
		return nil, errors.New("Choose a completed assistant reply from this conversation")
	}
	parentRunID := str(point, "runId")
	if parentRunID != "" {
		run, err := c.Store.Get("run", parentRunID)
		if err != nil {
			return nil, err
		}
		if str(run, "sessionId") != parentID || str(run, "workspaceId") != workspaceID || str(run, "status") != "completed" || run["incomplete"] == true {
			return nil, errors.New("The selected turn must belong to a completed run")
		}
	}
	title := strings.TrimSpace(str(p, "title"))
	if title == "" {
		parentTitle := []rune(str(parent, "title"))
		title = string(parentTitle[:min(len(parentTitle), 100)]) + " (branch)"
	}
	if len([]rune(title)) > 120 {
		return nil, errors.New("Conversation title exceeds 120 characters")
	}
	now := store.Now()
	branch := Doc{
		"id": store.ID(), "workspaceId": workspaceID, "title": title,
		"parentSessionId": parentID, "parentMessageId": messageID,
		"createdAt": now, "updatedAt": now,
	}
	if parentRunID != "" {
		branch["parentRunId"] = parentRunID
	}
	if err := c.Store.ForkSession(ctx, branch); err != nil {
		return nil, err
	}
	c.publishLiveEvent(LiveEvent{Type: "session_forked"})
	return branch, nil
}
