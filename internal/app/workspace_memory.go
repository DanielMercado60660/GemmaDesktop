package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"

	"gemmadesktop.local/app/internal/engine"
	"gemmadesktop.local/app/internal/store"
)

type memorySettings struct {
	Recall  bool `json:"recall"`
	Capture bool `json:"capture"`
}

func (c *Core) workspaceMemorySettings(workspaceID string) (memorySettings, error) {
	d, err := c.Store.Get("memory_settings", workspaceID)
	if errors.Is(err, store.ErrNotFound) {
		return memorySettings{}, nil
	}
	return memorySettings{Recall: d["recall"] == true, Capture: d["capture"] == true}, err
}

func (c *Core) memoryAction(ctx context.Context, method string, p Doc) (any, error) {
	workspaceID, err := required(p, "workspaceId")
	if err != nil {
		return nil, err
	}
	if _, err := c.Store.Get("workspace", workspaceID); err != nil {
		return nil, err
	}
	scope := workspaceID
	if p["global"] == true {
		scope = ""
	}
	id, rev := str(p, "id"), number(p, "revision", 0)
	switch method {
	case "memory.list":
		search := str(p, "query")
		if len(search) > 2048 {
			return nil, errors.New("Memory search is limited to 2 KiB")
		}
		facts, err := c.Store.MemoryFacts(ctx, workspaceID, search, true, 256)
		if err != nil {
			return nil, err
		}
		prefs, err := c.workspaceMemorySettings(workspaceID)
		return Doc{"facts": facts, "settings": prefs}, err
	case "memory.settings":
		updated, err := c.Store.Mutate("memory_settings", workspaceID, func(current Doc) (Doc, error) {
			if current == nil {
				current = Doc{"id": workspaceID}
			}
			for _, name := range []string{"recall", "capture"} {
				if supplied, present := p[name]; present {
					value, ok := supplied.(bool)
					if !ok {
						return nil, errors.New("Memory settings require true or false")
					}
					current[name] = value
				}
			}
			return current, nil
		})
		return memorySettings{Recall: updated["recall"] == true, Capture: updated["capture"] == true}, err
	case "memory.save":
		text := strings.TrimSpace(str(p, "text"))
		if !validFactText(text) {
			return nil, errors.New("Enter a plain text fact of up to 2 KiB")
		}
		if id == "" {
			created, err := c.Store.AddMemoryFact(ctx, store.MemoryFact{ID: store.ID(), WorkspaceID: scope, Text: text, Source: "user", Status: "active"})
			if err != nil {
				return nil, err
			}
			if !created {
				return nil, errors.New("This fact already exists or this scope has reached its 128-fact limit")
			}
			return Doc{}, nil
		}
		return Doc{}, c.Store.UpdateMemoryFact(ctx, scope, id, text, rev)
	case "memory.delete":
		return Doc{}, c.Store.DeleteMemoryFact(ctx, scope, id, rev)
	default:
		return nil, errors.New("Unknown memory action")
	}
}

func validFactText(s string) bool {
	return s != "" && len(s) <= 2048 && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func (c *Core) recalledFacts(ctx context.Context, workspaceID, prompt string) (*engine.ContextSource, error) {
	prompt = strings.ToValidUTF8(prompt[:min(8192, len(prompt))], "")
	if strings.TrimSpace(prompt) == "" {
		return nil, nil
	}
	facts, err := c.Store.MemoryFacts(ctx, workspaceID, prompt, false, 4)
	if err != nil || len(facts) == 0 {
		return nil, err
	}
	var body strings.Builder
	for _, fact := range facts {
		body.WriteString("- ")
		body.WriteString(fact.Text)
		body.WriteByte('\n')
	}
	text := body.String()
	hash := sha256.Sum256([]byte(text))
	return &engine.ContextSource{Kind: engine.WorkspaceMemorySource, Path: "approved facts", Content: text, SHA256: hex.EncodeToString(hash[:]), Scope: "workspace and user", TrustClass: "user-approved notes"}, nil
}

// The first pre-compaction pass records explicit memory requests in recent
// native user turns. It retains exact text and waits for approval before recall.
func (c *Core) suggestMemoryFacts(ctx context.Context, workspaceID, sessionID string, turns []string) error {
	if len(turns) == 0 {
		return nil
	}
	page, err := c.Store.MessagesBefore(sessionID, "", 80)
	if err != nil {
		return err
	}
	observed := make(map[string]string, len(page.Messages))
	for _, message := range page.Messages {
		if str(message, "role") == "user" {
			observed[strings.TrimSpace(str(message, "content"))] = str(message, "id")
		}
	}
	added := 0
	for _, turn := range turns {
		turn = strings.TrimSpace(turn)
		origin := observed[turn]
		if origin == "" {
			continue
		}
		lower := strings.ToLower(turn)
		for _, prefix := range []string{"remember that ", "remember:", "keep in mind that "} {
			if !strings.HasPrefix(lower, prefix) {
				continue
			}
			text := strings.TrimSpace(turn[len(prefix):])
			if !validFactText(text) || strings.ContainsAny(text, "\r\n") {
				break
			}
			created, err := c.Store.AddMemoryFact(ctx, store.MemoryFact{ID: store.ID(), WorkspaceID: workspaceID, Text: text, Source: "conversation", SourceID: origin, Status: "candidate"})
			if err != nil {
				return err
			}
			if created {
				added++
			}
			break
		}
		if added == 4 {
			break
		}
	}
	if added > 0 {
		c.publishLiveEvent(LiveEvent{Type: "memory_suggested"})
	}
	return nil
}
