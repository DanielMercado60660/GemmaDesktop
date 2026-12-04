package app

import (
	"errors"
	"strings"
	"unicode"

	"gemmadesktop.local/app/internal/store"
)

func chatModelChoice(value any) (Doc, error) {
	if value == nil {
		return nil, nil
	}
	choice := obj(value)
	model, runtimeID := str(choice, "model"), str(choice, "runtimeId")
	for _, field := range []string{model, runtimeID} {
		if field == "" || field != strings.TrimSpace(field) || len(field) > 512 || strings.ContainsFunc(field, unicode.IsControl) {
			return nil, errors.New("A conversation model requires a valid model name and runtime ID")
		}
	}
	return Doc{"model": model, "runtimeId": runtimeID}, nil
}

func (c *Core) createSession(p Doc) (Doc, error) {
	choice, err := chatModelChoice(p["chatModel"])
	if err != nil {
		return nil, err
	}
	workspaceID := str(p, "workspaceId")
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, err := c.Store.Get("workspace", workspaceID); err != nil {
		return nil, err
	}
	title := str(p, "title")
	if title == "" {
		title = "New conversation"
	}
	now := store.Now()
	session := Doc{"id": store.ID(), "workspaceId": workspaceID, "title": title, "createdAt": now, "updatedAt": now}
	if choice != nil {
		session["chatModel"] = choice
	}
	return session, c.Store.Put("session", session)
}

func (c *Core) saveSessionModel(p Doc) (Doc, error) {
	value, provided := p["chatModel"]
	if !provided {
		return nil, errors.New("Choose a conversation model or explicitly reset it to the default")
	}
	choice, err := chatModelChoice(value)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Store.Update("session", str(p, "sessionId"), func(session Doc) error {
		if str(session, "workspaceId") != str(p, "workspaceId") {
			return errors.New("This conversation belongs to a different workspace")
		}
		if choice == nil {
			delete(session, "chatModel")
		} else {
			session["chatModel"] = choice
		}
		return nil
	})
}
