import { useEffect, useRef, useState } from "react";
import { Bookmark, Search } from "lucide-react";
import { api } from "../bridge";
import { useConfirmation } from "./Confirmation";
import { Button, Field } from "./ui";

type Fact = {
  id: string;
  workspaceId: string;
  text: string;
  source: string;
  sourceId?: string;
  status: "active" | "candidate";
  revision: number;
};
type Settings = { recall: boolean; capture: boolean };
type MemoryState = { facts: Fact[]; settings: Settings };

export default function MemoryPane({ workspaceId }: { workspaceId: string }) {
  const confirm = useConfirmation();
  const [query, setQuery] = useState("");
  const [snapshot, setSnapshot] = useState<MemoryState>();
  const [revision, setRevision] = useState(0);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const changing = useRef(false);
  const [text, setText] = useState("");
  const [global, setGlobal] = useState(false);
  const [editing, setEditing] = useState<Fact>();

  useEffect(() => {
    let current = true;
    const timer = setTimeout(
      () => {
        void api<MemoryState>("memory.list", { workspaceId, query })
          .then((next) => {
            if (current) setSnapshot(next);
          })
          .catch((err: Error) => {
            if (current) setError(err.message);
          });
      },
      query ? 140 : 0,
    );
    return () => {
      current = false;
      clearTimeout(timer);
    };
  }, [workspaceId, query, revision]);

  async function write(method: string, values: object, clearDraft = false) {
    if (changing.current) return;
    changing.current = true;
    setBusy(true);
    setError("");
    try {
      const persisted = await api<Settings>(method, { workspaceId, ...values });
      if (method === "memory.settings")
        setSnapshot((value) => value && { ...value, settings: persisted });
      if (clearDraft) {
        setText("");
        setGlobal(false);
        setEditing(undefined);
      }
      setRevision((value) => value + 1);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setRevision((value) => value + 1);
    } finally {
      changing.current = false;
      setBusy(false);
    }
  }

  const identity = (fact: Fact) => ({
    id: fact.id,
    global: !fact.workspaceId,
    revision: fact.revision,
  });
  return (
    <section className="page-scroll memory-pane" aria-label="Workspace memory">
      <div className="section-heading">
        <div>
          <h1>Memory</h1>
          <p>
            Save facts for this workspace or your other Gemma conversations.
          </p>
        </div>
      </div>
      {error && (
        <p className="error-text" role="alert">
          {error}
        </p>
      )}
      {snapshot && (
        <fieldset className="capability-options panel" disabled={busy}>
          <legend>Use in this workspace</legend>
          <label className="checkbox-label">
            <input
              type="checkbox"
              checked={snapshot.settings.recall}
              onChange={(event) =>
                void write("memory.settings", {
                  recall: event.target.checked,
                })
              }
            />
            Recall relevant approved facts in chat
          </label>
          <label className="checkbox-label">
            <input
              type="checkbox"
              checked={snapshot.settings.capture}
              onChange={(event) =>
                void write("memory.settings", {
                  capture: event.target.checked,
                })
              }
            />
            Suggest facts from “Remember that …” when chat history is condensed
          </label>
        </fieldset>
      )}
      <form
        className="form-stack memory-edit panel"
        onSubmit={(event) => {
          event.preventDefault();
          if (text.trim())
            void write(
              "memory.save",
              { text, global, id: editing?.id, revision: editing?.revision },
              true,
            );
        }}
      >
        <Field label={editing ? "Edit fact" : "New fact"}>
          <textarea
            value={text}
            onChange={(event) => setText(event.target.value)}
            rows={2}
            maxLength={2048}
            disabled={busy}
          />
        </Field>
        <div className="memory-row-actions">
          <label className="checkbox-label">
            <input
              type="checkbox"
              checked={global}
              onChange={(event) => setGlobal(event.target.checked)}
              disabled={busy || !!editing}
            />
            Use in all workspaces
          </label>
          {editing && (
            <Button
              type="button"
              disabled={busy}
              onClick={() => {
                setEditing(undefined);
                setText("");
                setGlobal(false);
              }}
            >
              Cancel edit
            </Button>
          )}
          <Button
            variant="default"
            type="submit"
            disabled={busy || !text.trim()}
          >
            {editing ? "Save changes" : "Save fact"}
          </Button>
        </div>
      </form>
      <div className="memory-search">
        <Search size={15} aria-hidden="true" />
        <input
          aria-label="Search facts"
          placeholder="Search facts"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
        />
        <Button onClick={() => setRevision((value) => value + 1)}>
          Refresh
        </Button>
      </div>
      {!snapshot && !error && <p role="status">Loading memory…</p>}
      {snapshot?.facts.length === 0 && (
        <p>{query ? "No matching facts." : "No facts saved yet."}</p>
      )}
      <ul className="memory-facts">
        {snapshot?.facts.map((fact) => (
          <li key={fact.id} className="panel memory-fact">
            <Bookmark size={15} aria-hidden="true" />
            <div>
              <p>{fact.text}</p>
              <small>
                {fact.status === "candidate"
                  ? "Suggested from chat"
                  : fact.source === "conversation"
                    ? "Approved from chat"
                    : "Added by you"}
                {fact.workspaceId ? " · This workspace" : " · All workspaces"}
              </small>
              <div className="memory-row-actions">
                {fact.status === "candidate" && (
                  <Button
                    size="small"
                    disabled={busy}
                    onClick={() =>
                      void write("memory.save", {
                        ...identity(fact),
                        text: fact.text,
                      })
                    }
                  >
                    Keep fact
                  </Button>
                )}
                <Button
                  size="small"
                  variant="ghost"
                  disabled={busy}
                  onClick={() => {
                    setText(fact.text);
                    setGlobal(!fact.workspaceId);
                    setEditing(fact);
                  }}
                >
                  Edit
                </Button>
                <Button
                  size="small"
                  variant="ghost"
                  disabled={busy}
                  onClick={async () => {
                    if (
                      fact.status === "candidate" ||
                      (await confirm({
                        title: "Remove this fact?",
                        description: fact.text,
                        confirmLabel: "Remove fact",
                        danger: true,
                      }))
                    )
                      void write(
                        "memory.delete",
                        identity(fact),
                        editing?.id === fact.id,
                      );
                  }}
                >
                  {fact.status === "candidate" ? "Dismiss" : "Remove"}
                </Button>
              </div>
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}
