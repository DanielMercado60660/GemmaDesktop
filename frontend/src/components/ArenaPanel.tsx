import { useEffect, useState, type FormEvent } from "react";
import { GitCompareArrows, Play, Square } from "lucide-react";
import { api } from "../bridge";
import { checkContract, parseCheckCommand } from "../lib/checkCommand";
import type { PageProps } from "../management/shared";
import { useConfirmation } from "./Confirmation";
import { Button, Field, friendlyStatus } from "./ui";

interface ArenaResult {
  key: "baseline" | "candidate";
  agentName: string;
  model: string;
  status: string;
  durationMs?: number;
  content?: string;
  error?: string;
  patch?: string;
  patchDigest?: string;
  verification?: {
    verificationPassed?: boolean;
    checkOutcome?: string;
    exitCode?: number;
    stdout?: string;
    stderr?: string;
  };
  toolReceipts?: {
    tool: string;
    path?: string;
    status: string;
    error?: string;
  }[];
}

interface ArenaRecord {
  id: string;
  status: string;
  prompt: string;
  error?: string;
  baseCommit?: string;
  results: ArenaResult[];
  publication?: { status: string; arm: string; error?: string };
}

const running = (status?: string) =>
  status === "preparing" || status === "running";
const message = (err: unknown) =>
  err instanceof Error ? err.message : String(err);

export default function ArenaPanel({
  state,
  workspaceId,
  refreshKey,
}: PageProps & { refreshKey: number }) {
  const confirm = useConfirmation();
  const [baseline, setBaseline] = useState("");
  const [candidate, setCandidate] = useState("");
  const [prompt, setPrompt] = useState("");
  const [checkText, setCheckText] = useState("");
  const [history, setHistory] = useState<ArenaRecord[]>([]);
  const [selected, setSelected] = useState("");
  const [trial, setTrial] = useState<ArenaRecord>();
  const [refresh, setRefresh] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const check = parseCheckCommand(checkText);
  const profiles = state.agents.filter(
    (agent) =>
      agent.mode !== "read-only" &&
      (agent.runtimeId ||
        state.settings.defaultCompletionRuntimeId ||
        "ollama-default") === "ollama-default",
  );
  const isRunning =
    history.some((entry) => running(entry.status)) || running(trial?.status);

  useEffect(() => {
    if (!workspaceId) return;
    let alive = true;
    let timer: ReturnType<typeof setTimeout>;
    async function load() {
      try {
        const records = await api<ArenaRecord[]>("arena.list", { workspaceId });
        if (!alive) return;
        setHistory(records);
        const id = selected || records[0]?.id;
        if (id && !selected) {
          setSelected(id);
          return;
        }
        if (id) {
          const details = await api<ArenaRecord>("arena.get", { id });
          if (alive) setTrial(details);
        }
        if (alive && records.some((entry) => running(entry.status)))
          timer = setTimeout(() => void load(), 1200);
      } catch (err) {
        if (alive) setError(message(err));
      }
    }
    void load();
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [workspaceId, selected, refresh, refreshKey]);

  async function start(event: FormEvent) {
    event.preventDefault();
    if (isRunning || busy || !check.ok || !prompt.trim()) return;
    setBusy(true);
    setError("");
    try {
      const started = await api<ArenaRecord>("arena.start", {
        workspaceId,
        baselineAgentId: baseline,
        candidateAgentId: candidate,
        prompt: prompt.trim(),
        ...(check.argv.length
          ? { verificationContract: checkContract(check.argv) }
          : {}),
      });
      setTrial(started);
      setSelected(started.id);
      setRefresh((key) => key + 1);
    } catch (err) {
      setError(message(err));
    } finally {
      setBusy(false);
    }
  }

  async function cancel() {
    if (!trial || busy || !running(trial.status)) return;
    setBusy(true);
    setError("");
    try {
      await api("arena.cancel", { id: trial.id });
      setRefresh((key) => key + 1);
    } catch (err) {
      setError(message(err));
    } finally {
      setBusy(false);
    }
  }

  async function apply(arm: ArenaResult) {
    if (!trial || busy || !arm.patchDigest) return;
    const target = {
      workspaceId,
      id: trial.id,
      arm: arm.key,
      patchDigest: arm.patchDigest,
    };
    if (
      !(await confirm({
        title: `Apply ${arm.agentName}'s patch?`,
        description:
          "GemmaDesktop will verify the source revision and write the previewed changes to this workspace.",
        confirmLabel: "Apply patch",
        danger: true,
      }))
    )
      return;
    setBusy(true);
    setError("");
    try {
      const applied = await api<ArenaRecord>("arena.apply", target);
      setTrial(applied);
    } catch (err) {
      setError(message(err));
    } finally {
      setBusy(false);
      setRefresh((key) => key + 1);
    }
  }

  return (
    <section aria-label="Writable Arena">
      <div className="lab-layout">
        <form
          className="panel form-stack"
          onSubmit={(event) => void start(event)}
        >
          <div className="row-title">
            <GitCompareArrows size={20} />
            <h3>Writable Arena</h3>
          </div>
          <p>
            Run the same edit in isolated Git worktrees. Review the diffs before
            applying a patch.
          </p>
          <div className="form-grid">
            <Field label="Baseline agent">
              <select
                value={baseline}
                required
                onChange={(event) => setBaseline(event.target.value)}
              >
                <option value="">Choose baseline</option>
                {profiles.map((agent) => (
                  <option key={agent.id} value={agent.id}>
                    {agent.name}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="Candidate agent">
              <select
                value={candidate}
                onChange={(event) => setCandidate(event.target.value)}
              >
                <option value="">Single trial</option>
                {profiles.map((agent) => (
                  <option key={agent.id} value={agent.id}>
                    {agent.name}
                  </option>
                ))}
              </select>
            </Field>
          </div>
          <Field label="Task">
            <textarea
              rows={4}
              required
              value={prompt}
              onChange={(event) => setPrompt(event.target.value)}
            />
          </Field>
          <Field
            label="Check command (optional)"
            hint="Runs read-only in each worktree after the edit."
          >
            <input
              value={checkText}
              aria-invalid={!check.ok}
              onChange={(event) => setCheckText(event.target.value)}
            />
          </Field>
          {!check.ok && (
            <p className="inline-error" role="alert">
              {check.error}
            </p>
          )}
          <Button
            type="submit"
            variant="default"
            loading={busy}
            disabled={
              !workspaceId ||
              !baseline ||
              baseline === candidate ||
              !prompt.trim() ||
              !check.ok ||
              isRunning
            }
          >
            <Play size={15} /> Run Arena
          </Button>
          {!workspaceId && (
            <p className="small muted">
              Select a Git workspace to run a trial.
            </p>
          )}
        </form>
        <div className="panel">
          <h3>Arena history</h3>
          {history.length ? (
            <div className="experiment-list">
              {history.map((entry) => (
                <button
                  key={entry.id}
                  type="button"
                  aria-pressed={selected === entry.id}
                  onClick={() => {
                    if (selected !== entry.id) {
                      setTrial(undefined);
                      setSelected(entry.id);
                    }
                  }}
                >
                  <GitCompareArrows size={16} />
                  <span>
                    <strong>{entry.prompt}</strong>
                    <small>{friendlyStatus(entry.status)}</small>
                  </span>
                </button>
              ))}
            </div>
          ) : (
            <p>No trials yet.</p>
          )}
        </div>
      </div>
      {error && (
        <p className="inline-error" role="alert">
          {error}
        </p>
      )}
      {trial && (
        <div>
          {running(trial.status) && (
            <p role="status">
              {trial.status === "preparing"
                ? "Preparing worktrees"
                : "Running Arena"}{" "}
              <Button
                size="small"
                disabled={busy}
                onClick={() => void cancel()}
              >
                <Square size={13} /> Cancel trial
              </Button>
            </p>
          )}
          {trial.error && (
            <p className="inline-error" role="alert">
              {trial.error}
            </p>
          )}
          {trial.publication?.status === "committed" && (
            <p role="status">Applied the {trial.publication.arm} patch.</p>
          )}
          {trial.publication?.status === "recovery_required" && (
            <p className="inline-error" role="alert">
              {trial.publication.error ||
                "The patch publication needs recovery."}
            </p>
          )}
          <div className="evaluation-results">
            {trial.results.map((arm) => (
              <article key={arm.key} className="evaluation-result panel">
                <h3>{arm.agentName}</h3>
                <p>
                  {arm.model} · {friendlyStatus(arm.status)}
                  {arm.durationMs !== undefined
                    ? ` · ${(arm.durationMs / 1000).toFixed(1)} s`
                    : ""}
                </p>
                {arm.error && <p className="inline-error">{arm.error}</p>}
                {arm.content && (
                  <p className="evaluation-content">{arm.content}</p>
                )}
                {arm.verification && (
                  <details>
                    <summary>
                      {arm.verification.verificationPassed
                        ? "Check passed"
                        : `Check ${arm.verification.checkOutcome || "failed"}`}
                    </summary>
                    <pre className="evaluation-content">
                      {[arm.verification.stdout, arm.verification.stderr]
                        .filter(Boolean)
                        .join("\n") ||
                        `Exit ${arm.verification.exitCode ?? "unknown"}`}
                    </pre>
                  </details>
                )}
                {!!arm.toolReceipts?.length && (
                  <details>
                    <summary>Tool receipts ({arm.toolReceipts.length})</summary>
                    <ul>
                      {arm.toolReceipts.map((receipt, index) => (
                        <li key={index}>
                          {receipt.tool}
                          {receipt.path ? ` · ${receipt.path}` : ""} ·{" "}
                          {friendlyStatus(receipt.status)}
                          {receipt.error ? ` · ${receipt.error}` : ""}
                        </li>
                      ))}
                    </ul>
                  </details>
                )}
                {arm.patch && (
                  <details open>
                    <summary>Patch</summary>
                    <pre className="evaluation-content">{arm.patch}</pre>
                  </details>
                )}
                {arm.status === "completed" &&
                  arm.patch &&
                  !running(trial.status) &&
                  ["completed", "failed"].includes(trial.status) &&
                  !["committed", "applying", "recovery_required"].includes(
                    trial.publication?.status || "",
                  ) && (
                    <Button
                      size="small"
                      disabled={busy}
                      onClick={() => void apply(arm)}
                    >
                      Apply {arm.key} patch
                    </Button>
                  )}
              </article>
            ))}
          </div>
        </div>
      )}
    </section>
  );
}
