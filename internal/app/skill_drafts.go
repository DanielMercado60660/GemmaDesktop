package app

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"gemmadesktop.local/app/internal/engine"
	"gemmadesktop.local/app/internal/store"
)

//go:embed starter_skills/*.md
var starterSkills embed.FS

const maxSkillDraftMarkdown = 20 << 10

func listStarterSkills() (Doc, error) {
	entries, err := fs.ReadDir(starterSkills, "starter_skills")
	if err != nil {
		return nil, err
	}
	items := make([]Doc, 0, len(entries))
	for _, entry := range entries {
		id := strings.TrimSuffix(entry.Name(), ".md")
		text, err := starterSkillMarkdown(id)
		if err != nil {
			return nil, err
		}
		pack, err := engine.ReviseSkillText([]byte(text), engine.SkillPackage{})
		if err != nil {
			return nil, err
		}
		items = append(items, Doc{"id": id, "name": pack.Name, "description": pack.Description})
	}
	return Doc{"items": items}, nil
}

func starterSkillMarkdown(id string) (string, error) {
	if id == "" || strings.ContainsAny(id, "/\\.") {
		return "", errors.New("unknown starter skill")
	}
	text, err := starterSkills.ReadFile("starter_skills/" + id + ".md")
	if errors.Is(err, fs.ErrNotExist) {
		return "", errors.New("unknown starter skill")
	}
	return string(text), err
}

func (c *Core) listSkillDrafts() (Doc, error) {
	rows, err := c.Store.List("skill_draft")
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		delete(row, "markdown")
	}
	return Doc{"items": rows}, nil
}

func (c *Core) skillDraftTemplate(baseID string) (Doc, error) {
	base, err := c.skillDraftBase(baseID, "")
	if err != nil {
		return nil, err
	}
	if base.ID == "" {
		return nil, errors.New("select the skill version to revise")
	}
	return Doc{"markdown": string(base.Files["SKILL.md"]), "baseDigest": base.Digest}, nil
}

func (c *Core) createSkillDraft(p Doc) (Doc, error) {
	c.skillGuard.Lock()
	defer c.skillGuard.Unlock()
	baseID := str(p, "baseSkillId")
	base, err := c.skillDraftBase(baseID, "")
	if err != nil {
		return nil, err
	}
	if base.ID != "" && str(p, "baseDigest") != base.Digest {
		return nil, errors.New("the base skill revision changed; reload it before drafting")
	}
	text := str(p, "markdown")
	starter := str(p, "starterId")
	if starter != "" {
		if text != "" || baseID != "" {
			return nil, errors.New("choose a starter or provide editing content")
		}
		text, err = starterSkillMarkdown(starter)
		if err != nil {
			return nil, err
		}
	}
	pack, err := validateSkillDraft(text, base)
	if err != nil {
		return nil, err
	}
	row := Doc{"id": store.ID(), "name": pack.Name, "description": pack.Description, "markdown": text,
		"digest": pack.Digest, "baseSkillId": baseID, "baseDigest": base.Digest, "starterId": starter,
		"status": "pending", "createdAt": store.Now()}
	return row, c.Store.CreateOnce("skill_draft", str(row, "id"), row)
}

func (c *Core) resolveSkillDraft(p Doc, approve bool) (Doc, error) {
	c.skillGuard.Lock()
	defer c.skillGuard.Unlock()
	id := str(p, "id")
	draft, err := c.Store.Get("skill_draft", id)
	if err != nil {
		return nil, err
	}
	if str(p, "expectedDigest") == "" || str(p, "expectedDigest") != str(draft, "digest") {
		return nil, errors.New("the draft changed; review its current contents before continuing")
	}
	outcome := "rejected"
	if approve {
		outcome = "approved"
	}
	if str(draft, "status") == outcome {
		return draft, nil
	}
	if str(draft, "status") != "pending" {
		return nil, errors.New("this draft already has a decision")
	}
	if approve {
		base, err := c.skillDraftBase(str(draft, "baseSkillId"), id)
		if err != nil {
			return nil, err
		}
		if base.Digest != str(draft, "baseDigest") {
			return nil, errors.New("the base revision changed; create a new draft")
		}
		pack, err := validateSkillDraft(str(draft, "markdown"), base)
		if err != nil {
			return nil, err
		}
		if pack.Digest != str(draft, "digest") {
			return nil, errors.New("the staged skill digest is invalid")
		}
		installed, err := c.Store.Get("skill", pack.Digest)
		switch {
		case err == nil:
			if str(installed, "draftId") != id {
				return nil, errors.New("this exact skill version is already imported")
			}
		case errors.Is(err, store.ErrNotFound):
			if _, err = c.installSkillPack(pack, "Skill draft "+id, Doc{"parentSkillId": base.ID, "draftId": id}); err != nil {
				return nil, err
			}
		default:
			return nil, err
		}
		draft["installedSkillId"] = pack.Digest
	}
	draft["status"], draft["decidedAt"] = outcome, store.Now()
	return draft, c.Store.Put("skill_draft", draft)
}

func (c *Core) skillDraftBase(id, draftID string) (engine.SkillPackage, error) {
	if id == "" {
		return engine.SkillPackage{}, nil
	}
	row, err := c.Store.Get("skill", id)
	if err != nil {
		return engine.SkillPackage{}, err
	}
	if row["archived"] == true {
		return engine.SkillPackage{}, errors.New("the base skill is archived")
	}
	rows, err := c.Store.List("skill")
	if err != nil {
		return engine.SkillPackage{}, err
	}
	for _, other := range rows {
		if str(other, "parentSkillId") == id && str(other, "draftId") != draftID {
			return engine.SkillPackage{}, errors.New("a newer revision was approved; start a draft from that version")
		}
	}
	return readImportedSkill(row)
}

func validateSkillDraft(markdown string, base engine.SkillPackage) (engine.SkillPackage, error) {
	if len(markdown) > maxSkillDraftMarkdown || strings.TrimSpace(markdown) == "" {
		return engine.SkillPackage{}, errors.New("provide a SKILL.md draft of at most 20 KiB")
	}
	pack, err := engine.ReviseSkillText([]byte(markdown), base)
	if err != nil {
		return engine.SkillPackage{}, err
	}
	if pack.Digest == base.Digest {
		return engine.SkillPackage{}, errors.New("update the skill body or description before staging a revision")
	}
	if _, err = turnSkillSource(pack); err != nil {
		return engine.SkillPackage{}, fmt.Errorf("skill draft: %w", err)
	}
	return pack, nil
}
