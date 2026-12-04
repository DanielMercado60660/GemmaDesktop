import { useEffect, useState } from "react";
import { BookOpen, Pencil, Plus } from "lucide-react";
import { api } from "../bridge";
import type { Action } from "../management/shared";
import type { Skill } from "../types";
import { Button, Field, Modal } from "./ui";

type Starter = { id: string; name: string; description: string };
type Draft = Starter & {
  digest: string;
  status: "pending" | "approved" | "rejected";
  markdown?: string;
  baseSkillId?: string;
};
type Editor = {
  markdown: string;
  baseSkillId?: string;
  baseDigest?: string;
};

const template =
  "---\nname: new-skill\ndescription: Describe when to use this skill.\n---\n\n";

export default function SkillDrafts({
  skills,
  action,
}: {
  skills: Skill[];
  action: Action;
}) {
  const [drafts, setDrafts] = useState<Draft[]>([]);
  const [starters, setStarters] = useState<Starter[]>([]);
  const [starter, setStarter] = useState("");
  const [baseId, setBaseId] = useState("");
  const [editor, setEditor] = useState<Editor>();
  const [selected, setSelected] = useState<Draft>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let alive = true;
    void Promise.all([
      api<{ items: Draft[] }>("skill.draft.list"),
      api<{ items: Starter[] }>("skill.starters"),
    ]).then(
      ([draftResponse, starterResponse]) => {
        if (!alive) return;
        setDrafts(draftResponse.items);
        setStarters(starterResponse.items);
      },
      (reason: unknown) => {
        if (alive)
          setError(reason instanceof Error ? reason.message : String(reason));
      },
    );
    return () => {
      alive = false;
    };
  }, []);

  function record(draft: Draft) {
    setDrafts((previous) => [
      ...previous.filter((item) => item.id !== draft.id),
      draft,
    ]);
    setSelected(draft);
  }

  async function stage(input: Editor | { starterId: string }) {
    setBusy(true);
    try {
      const result = await action<Draft>("skill.draft.create", input);
      if (result) {
        setEditor(undefined);
        record(result);
      }
    } finally {
      setBusy(false);
    }
  }

  async function revise() {
    if (!baseId) return;
    setBusy(true);
    try {
      const source = await action<Editor>("skill.draft.template", {
        baseSkillId: baseId,
      });
      if (source) setEditor({ ...source, baseSkillId: baseId });
    } finally {
      setBusy(false);
    }
  }

  async function review(id: string) {
    setBusy(true);
    try {
      const draft = await action<Draft>("skill.draft.get", { id });
      if (draft) record(draft);
    } finally {
      setBusy(false);
    }
  }

  async function decide(outcome: "approve" | "reject") {
    if (!selected) return;
    setBusy(true);
    try {
      const draft = await action<Draft>(`skill.draft.${outcome}`, {
        id: selected.id,
        expectedDigest: selected.digest,
      });
      if (draft) record(draft);
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="panel form-stack" aria-label="Skill drafts">
      <div className="connection-main">
        <div className="flex-1">
          <h2>Skill drafts</h2>
          <p>
            Review the exact instructions before importing a version for use in
            an agent profile.
          </p>
        </div>
        <Button
          disabled={busy}
          onClick={() => setEditor({ markdown: template })}
        >
          <Plus size={15} />
          New draft
        </Button>
      </div>
      {error && (
        <p className="error-text" role="alert">
          {error}
        </p>
      )}
      {starters.length > 0 && (
        <div className="inline-form">
          <select
            aria-label="Starter skill"
            value={starter}
            onChange={(e) => setStarter(e.target.value)}
          >
            <option value="">Choose a starter skill</option>
            {starters.map((item) => (
              <option value={item.id} key={item.id}>
                {item.name}
              </option>
            ))}
          </select>
          <Button
            disabled={!starter || busy}
            onClick={() => stage({ starterId: starter })}
          >
            <BookOpen size={15} />
            Draft from starter
          </Button>
        </div>
      )}
      {skills.length > 0 && (
        <div className="inline-form">
          <select
            aria-label="Skill version to revise"
            value={baseId}
            onChange={(e) => setBaseId(e.target.value)}
          >
            <option value="">Choose a version to revise</option>
            {skills.map((item) => (
              <option value={item.id} key={item.id}>
                {item.name} · {item.id.slice(0, 12)}
              </option>
            ))}
          </select>
          <Button disabled={!baseId || busy} onClick={revise}>
            <Pencil size={15} />
            Draft a revision
          </Button>
        </div>
      )}
      {drafts.length > 0 && (
        <div className="stack-list">
          {drafts
            .slice()
            .reverse()
            .map((item) => (
              <div className="connection-main" key={item.id}>
                <div className="flex-1">
                  <strong>{item.name}</strong>{" "}
                  <span className="tag">{item.status}</span>
                  <p>{item.description}</p>
                </div>
                <Button
                  size="small"
                  disabled={busy}
                  onClick={() => review(item.id)}
                >
                  Open draft
                </Button>
              </div>
            ))}
        </div>
      )}
      <Modal
        open={!!editor}
        onClose={() => setEditor(undefined)}
        title="Stage a skill draft"
        wide
      >
        {editor && (
          <form
            className="form-stack"
            onSubmit={(event) => {
              event.preventDefault();
              void stage(editor);
            }}
          >
            <Field label="SKILL.md">
              <textarea
                className="mono"
                rows={14}
                required
                spellCheck={false}
                value={editor.markdown}
                onChange={(event) =>
                  setEditor({ ...editor, markdown: event.target.value })
                }
              />
            </Field>
            <div className="modal-actions">
              <Button type="button" onClick={() => setEditor(undefined)}>
                Cancel
              </Button>
              <Button variant="default" type="submit" loading={busy}>
                Stage draft
              </Button>
            </div>
          </form>
        )}
      </Modal>
      <Modal
        open={!!selected}
        onClose={() => setSelected(undefined)}
        title={selected ? `Review ${selected.name}` : "Review draft"}
        description="Approval imports these instructions as a pinned skill. Select it explicitly in a profile to give an agent access."
        wide
      >
        {selected && (
          <div className="form-stack">
            <p>
              <span className="tag">{selected.status}</span>{" "}
              <code>{selected.digest.slice(0, 16)}</code>
            </p>
            <pre className="json-view">{selected.markdown}</pre>
            <div className="modal-actions">
              <Button onClick={() => setSelected(undefined)}>Close</Button>
              {selected.status === "pending" && (
                <>
                  <Button disabled={busy} onClick={() => decide("reject")}>
                    Reject draft
                  </Button>
                  <Button
                    variant="default"
                    loading={busy}
                    onClick={() => decide("approve")}
                  >
                    Approve and import
                  </Button>
                </>
              )}
            </div>
          </div>
        )}
      </Modal>
    </section>
  );
}
