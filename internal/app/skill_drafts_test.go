package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillDraftApprovalPreservesPinnedParentAndRejectsStaleRevision(t *testing.T) {
	c := milestoneCore(t)
	source := t.TempDir()
	if err := os.Mkdir(filepath.Join(source, "references"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "references", "details.md"), []byte("Pinned reference."), 0600); err != nil {
		t.Fatal(err)
	}
	first := "---\nname: example\ndescription: Example procedure\n---\nRead reference details.\n"
	if err := os.WriteFile(filepath.Join(source, "SKILL.md"), []byte(first), 0600); err != nil {
		t.Fatal(err)
	}
	base := callIntegration(t, c, "skill.import", Doc{"path": source})
	baseID := str(base, "id")
	a := callIntegration(t, c, "skill.draft.create", Doc{"baseSkillId": baseID, "baseDigest": baseID, "markdown": first + "\nCheck the output."})
	b := callIntegration(t, c, "skill.draft.create", Doc{"baseSkillId": baseID, "baseDigest": baseID, "markdown": first + "\nReview the input."})
	if _, err := c.Store.Get("skill", str(a, "digest")); err == nil {
		t.Fatal("staged skill was installed before approval")
	}
	if _, err := c.Call(t.Context(), "skill.draft.approve", Doc{"id": a["id"], "expectedDigest": "different"}); err == nil {
		t.Fatal("approval accepted a different digest")
	}
	approved := callIntegration(t, c, "skill.draft.approve", Doc{"id": a["id"], "expectedDigest": a["digest"]})
	if approved["status"] != "approved" || approved["installedSkillId"] != a["digest"] {
		t.Fatalf("incorrect approval receipt: %v", approved)
	}
	child, err := c.Store.Get("skill", str(approved, "installedSkillId"))
	if err != nil || child["parentSkillId"] != baseID {
		t.Fatalf("revision lost its parent: %v %v", child, err)
	}
	snapshot, err := readImportedSkill(child)
	if err != nil || string(snapshot.Files["references/details.md"]) != "Pinned reference." {
		t.Fatalf("revision lost a pinned resource: %v", err)
	}
	old, err := readImportedSkill(base)
	if err != nil || string(old.Files["SKILL.md"]) != first {
		t.Fatalf("revision modified its parent: %v", err)
	}
	if _, err := c.Call(t.Context(), "skill.draft.approve", Doc{"id": b["id"], "expectedDigest": b["digest"]}); err == nil || !strings.Contains(err.Error(), "newer revision") {
		t.Fatalf("a stale draft was accepted: %v", err)
	}
	rejected := callIntegration(t, c, "skill.draft.reject", Doc{"id": b["id"], "expectedDigest": b["digest"]})
	if rejected["status"] != "rejected" {
		t.Fatalf("rejection was not persisted: %v", rejected)
	}
	if _, err := c.Store.Get("skill", str(b, "digest")); err == nil {
		t.Fatal("rejected skill was installed")
	}
}

func TestStarterSkillIsReviewedBeforeImport(t *testing.T) {
	c := milestoneCore(t)
	starters := callIntegration(t, c, "skill.starters", nil)
	if items, ok := starters["items"].([]any); !ok || len(items) == 0 {
		t.Fatalf("starter list was empty: %v", starters)
	}
	draft := callIntegration(t, c, "skill.draft.create", Doc{"starterId": "repo-cartographer"})
	if draft["status"] != "pending" || draft["name"] != "repo-cartographer" {
		t.Fatalf("unexpected starter draft: %v", draft)
	}
	if _, err := c.Store.Get("skill", str(draft, "digest")); err == nil {
		t.Fatal("starter import bypassed approval")
	}
	callIntegration(t, c, "skill.draft.approve", Doc{"id": draft["id"], "expectedDigest": draft["digest"]})
	if _, err := c.Store.Get("skill", str(draft, "digest")); err != nil {
		t.Fatal(err)
	}
}
