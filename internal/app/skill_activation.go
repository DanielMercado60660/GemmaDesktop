package app

import (
	"errors"
	"strings"

	"gemmadesktop.local/app/internal/engine"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
)

const turnSkillBodyLimit = 16 << 10

func (c *Core) turnSkillChoices(p Doc) (Doc, error) {
	workspaceID, err := required(p, "workspaceId")
	if err != nil {
		return nil, err
	}
	if _, err = c.Store.Get("workspace", workspaceID); err != nil {
		return nil, err
	}
	agentID := str(p, "agentId")
	if agentID == "" {
		agentID = "default"
	}
	agent, err := c.Store.Get("agent", agentID)
	if err != nil {
		return nil, err
	}
	agent, _, qualified, err := c.applyQualifiedProfile(workspaceID, agent)
	if err != nil {
		return nil, err
	}
	if qualified != nil {
		return Doc{"items": []Doc{}, "reason": "A qualified profile keeps its evaluated instructions."}, nil
	}
	workflow, err := c.harnessSelectedWorkflow(workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	if workflow != nil {
		return Doc{"items": []Doc{}, "reason": "The selected agent uses a workflow."}, nil
	}
	agents, err := c.freezeRunAgents(agent, nil, workspaceID)
	if err != nil {
		return nil, err
	}
	items := []Doc{}
	for _, current := range agents {
		if str(current.Agent, "id") != agentID {
			continue
		}
		for _, pack := range current.Skills {
			if _, err := turnSkillSource(pack); err == nil {
				items = append(items, Doc{"id": pack.ID, "name": pack.Name, "description": pack.Description, "digest": pack.Digest})
			}
		}
	}
	return Doc{"items": items}, nil
}

func resolveTurnSkill(raw any, packages []engine.SkillPackage, allowed bool) (*engine.ContextSource, error) {
	if raw == nil {
		return nil, nil
	}
	id, ok := raw.(string)
	if !ok || id == "" || strings.TrimSpace(id) != id {
		return nil, errors.New("choose a valid pinned skill")
	}
	if !allowed {
		return nil, errors.New("skill selection is available for ordinary chats outside qualified profiles")
	}
	for _, pack := range packages {
		if pack.ID == id {
			source, err := turnSkillSource(pack)
			return &source, err
		}
	}
	return nil, errors.New("the pinned skill is not available to the selected agent")
}

func turnSkillSource(pack engine.SkillPackage) (engine.ContextSource, error) {
	_, body, err := skill.ParseBytes(pack.Files["SKILL.md"])
	if err != nil {
		return engine.ContextSource{}, err
	}
	if len(body) > turnSkillBodyLimit || strings.TrimSpace(body) == "" {
		return engine.ContextSource{}, errors.New("selected skill needs a nonempty body of at most 16 KiB")
	}
	return auditSource(engine.SkillActivationSource, pack.Name+"/SKILL.md", "current turn; package SHA256="+pack.Digest, "untrusted_instruction_resources", []byte(body), true), nil
}
