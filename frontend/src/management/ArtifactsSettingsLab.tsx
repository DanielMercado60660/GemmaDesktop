import { lazy, Suspense, useEffect, useState, type FormEvent } from "react";
import {
  Play,
  Square,
  FolderOpen,
  ExternalLink,
  FileBox,
  FlaskConical,
  Settings2,
  Download,
  ChevronRight,
  Shield,
  Server,
  Check,
} from "lucide-react";
import type { Artifact } from "../types";
import { api } from "../bridge";
import {
  createArtifactLoader,
  artifactContent,
  type ArtifactPreviewState,
} from "../lib/artifactPreview";
import { isCompletionModel } from "../lib/modelCapabilities";
import { completionModels, modelReadiness } from "../lib/readiness";
import { providerName } from "../lib/managedRuntime";
import ManagedRuntimePanel from "../components/ManagedRuntimePanel";
import ExecutionSettings from "../components/ExecutionSettings";
import HarnessWorkbench from "../HarnessWorkbench";
import {
  Button,
  Modal,
  Field,
  Empty,
  SectionHeader,
  formatBytes,
  friendlyStatus,
} from "../components/ui";
import { JsonDetails, type PageProps } from "./shared";

const CodeEditor = lazy(() => import("../components/CodeEditor"));

export function ArtifactsPage({ state, action, workspaceId }: PageProps) {
  const [all, setAll] = useState(false),
    [selected, setSelected] = useState<string>("");
  const [preview, setPreview] = useState<ArtifactPreviewState>({
    status: "idle",
    id: "",
  });
  const [loader] = useState(() =>
    createArtifactLoader(
      (id) => api<Artifact>("artifact.get", { id }),
      setPreview,
    ),
  );
  useEffect(() => {
    void loader.select(selected);
    return () => loader.invalidate();
  }, [loader, selected]);
  const artifacts = state.artifacts.filter(
    (a) => all || !workspaceId || a.workspaceId === workspaceId,
  );
  const artifact = state.artifacts.find((a) => a.id === selected);
  const selectedPreview = preview.id === selected ? preview : undefined;
  const details =
    selectedPreview?.status === "ready" ? selectedPreview.artifact : undefined;
  const contents = artifactContent(details);
  return (
    <div className="page-scroll">
      <SectionHeader
        eyebrow="The work, ready to use"
        title="Artifacts"
        description="Files and deliverables produced by your runs, with their source and location."
        actions={
          <label className="checkbox-label">
            <input
              type="checkbox"
              checked={all}
              onChange={(e) => setAll(e.target.checked)}
            />
            All workspaces
          </label>
        }
      />
      {artifacts.length ? (
        <div className="artifact-grid">
          {artifacts.map((a) => (
            <article key={a.id} className="artifact-card">
              <button
                className="artifact-preview"
                onClick={() => setSelected(a.id)}
                aria-label={`Inspect ${a.name}`}
              >
                <FileBox size={38} />
                <span>{a.mediaType || "FILE"}</span>
              </button>
              <div className="artifact-body">
                <h3 title={a.name}>{a.name}</h3>
                <p>
                  {formatBytes(a.size)} <span>·</span>{" "}
                  {new Date(a.createdAt).toLocaleDateString()}
                </p>
                <div className="row-actions">
                  <Button
                    size="small"
                    onClick={() => action("artifact.open", { id: a.id })}
                  >
                    <ExternalLink size={13} />
                    Open
                  </Button>
                  <Button
                    size="small"
                    variant="ghost"
                    onClick={() => action("artifact.reveal", { id: a.id })}
                  >
                    <FolderOpen size={14} />
                    Reveal
                  </Button>
                </div>
              </div>
            </article>
          ))}
        </div>
      ) : (
        <Empty
          icon={<FileBox size={31} />}
          title="Good work leaves something behind"
          description="Generated documents, reports, and changed files will appear here as your agents work."
        />
      )}
      <Modal
        open={!!artifact}
        onClose={() => setSelected("")}
        title={artifact?.name || "Artifact"}
        description="Artifact details"
        wide={contents.kind !== "none"}
      >
        <div className="detail-list">
          <div>
            <span>Location</span>
            <code>{artifact?.path}</code>
          </div>
          <div>
            <span>Media type</span>
            <span>{artifact?.mediaType || "Unknown"}</span>
          </div>
          <div>
            <span>Size</span>
            <span>{formatBytes(artifact?.size)}</span>
          </div>
          <div>
            <span>Run</span>
            <code>{artifact?.runId}</code>
          </div>
        </div>
        {selected &&
          (!selectedPreview || selectedPreview.status === "loading") && (
            <p className="muted" role="status">
              Loading artifact contents…
            </p>
          )}
        {selectedPreview?.status === "error" && (
          <div className="notice error" role="alert">
            <div>
              <strong>Artifact contents could not be loaded</strong>
              <p>{selectedPreview.error}</p>
            </div>
            <Button onClick={() => void loader.select(selected)}>Retry</Button>
          </div>
        )}
        {selectedPreview?.status === "ready" && contents.kind === "none" && (
          <p className="muted">
            This artifact has no saved inline text preview. Use Open file or
            Show in Finder to inspect it.
          </p>
        )}
        {details && contents.kind !== "none" && (
          <div className="artifact-editor">
            <Suspense
              fallback={<p className="muted">Opening code comparison…</p>}
            >
              <CodeEditor
                key={details.id}
                path={details.path}
                value={contents.after}
                original={
                  contents.kind === "diff" ? contents.before : undefined
                }
                readOnly
                theme={state.settings.theme}
              />
            </Suspense>
          </div>
        )}
        <div className="modal-actions">
          <Button
            onClick={() =>
              artifact && action("artifact.reveal", { id: artifact.id })
            }
          >
            <FolderOpen size={15} />
            Show in Finder
          </Button>
          <Button
            variant="default"
            onClick={() =>
              artifact && action("artifact.open", { id: artifact.id })
            }
          >
            Open file
            <ExternalLink size={15} />
          </Button>
        </div>
      </Modal>
    </div>
  );
}

export function SettingsPage({ state, action, workspaceId }: PageProps) {
  const [draft, setDraft] = useState(state.settings),
    [saving, setSaving] = useState(false),
    [modelError, setModelError] = useState(""),
    [diagnosticsPath, setDiagnosticsPath] = useState("");
  useEffect(() => setDraft(state.settings), [JSON.stringify(state.settings)]);
  const settingsModels = completionModels(
    state,
    draft.defaultCompletionRuntimeId || "ollama-default",
  );
  async function submit(e: FormEvent) {
    e.preventDefault();
    setModelError("");
    if (
      !isCompletionModel(
        settingsModels.find((m) => m.name === draft.defaultModel) || {
          name: draft.defaultModel,
        },
      )
    ) {
      setModelError(
        "The default must be a local completion model. Embedding models are used for indexing.",
      );
      return;
    }
    if (
      draft.defaultCompletionRuntimeId &&
      draft.defaultCompletionRuntimeId !== "ollama-default" &&
      !settingsModels.some(
        (model) =>
          model.name === draft.defaultModel && isCompletionModel(model),
      )
    ) {
      setModelError(
        "Choose an installed completion model for this managed runtime.",
      );
      return;
    }
    setSaving(true);
    await action("settings.save", draft);
    setSaving(false);
  }
  return (
    <div className="page-scroll">
      <SectionHeader
        eyebrow="Make the space yours"
        title="Settings"
        description="Control your runtime, defaults, and workspace experience."
      />
      <form className="settings-form" onSubmit={submit}>
        <section className="settings-section">
          <div className="settings-label">
            <Server size={20} />
            <h3>Model runtime</h3>
            <p>
              Choose a completion runtime. Ollama continues to handle video and
              embeddings.
            </p>
          </div>
          <div className="form-stack">
            <Field label="Default completion runtime">
              <select
                value={draft.defaultCompletionRuntimeId || "ollama-default"}
                onChange={(event) => {
                  const runtimeId = event.target.value;
                  setDraft({
                    ...draft,
                    defaultCompletionRuntimeId: runtimeId,
                    defaultModel:
                      completionModels(state, runtimeId).filter(
                        isCompletionModel,
                      )[0]?.name || "",
                  });
                }}
              >
                <option value="ollama-default">External Ollama</option>
                {state.managedRuntime?.catalog
                  .filter((build) =>
                    state.managedRuntime?.installed.some(
                      (item) => item.id === build.id,
                    ),
                  )
                  .map((build) => (
                    <option value={build.id} key={build.id}>
                      {providerName(build.provider)} · {build.id}
                    </option>
                  ))}
                {draft.defaultCompletionRuntimeId &&
                  draft.defaultCompletionRuntimeId !== "ollama-default" &&
                  !state.managedRuntime?.catalog.some(
                    (build) => build.id === draft.defaultCompletionRuntimeId,
                  ) && (
                    <option value={draft.defaultCompletionRuntimeId}>
                      {draft.defaultCompletionRuntimeId} (unavailable)
                    </option>
                  )}
              </select>
            </Field>
            <Field label="Ollama address">
              <input
                required
                type="url"
                value={draft.ollamaUrl}
                onChange={(e) =>
                  setDraft({ ...draft, ollamaUrl: e.target.value })
                }
              />
            </Field>
            <Field label="Default model">
              <input
                required
                value={draft.defaultModel}
                onChange={(e) =>
                  setDraft({ ...draft, defaultModel: e.target.value })
                }
                list="installed-models"
              />
              <datalist id="installed-models">
                {settingsModels.filter(isCompletionModel).map((m) => (
                  <option key={m.name}>{m.name}</option>
                ))}
              </datalist>
              {modelError && (
                <small className="error-text" role="alert">
                  {modelError}
                </small>
              )}
            </Field>
            <Field
              label="Context size"
              hint="Larger contexts use more memory. The runtime and selected model may impose additional limits."
            >
              <input
                required
                type="number"
                min={1024}
                max={131072}
                step={1024}
                value={draft.contextSize}
                onChange={(e) =>
                  setDraft({ ...draft, contextSize: Number(e.target.value) })
                }
              />
            </Field>
          </div>
        </section>
        <section className="settings-section">
          <div className="settings-label">
            <Shield size={20} />
            <h3>Execution defaults</h3>
            <p>Boundaries stay enforced by the application.</p>
          </div>
          <div className="form-stack">
            <Field label="Default mode">
              <select
                value={draft.mode}
                onChange={(e) => setDraft({ ...draft, mode: e.target.value })}
              >
                <option value="approval">Ask before changes</option>
                <option value="read-only">Read only</option>
              </select>
            </Field>
            <Field label="Maximum steps per run">
              <input
                type="number"
                min={1}
                max={100}
                value={draft.maxSteps}
                onChange={(e) =>
                  setDraft({ ...draft, maxSteps: Number(e.target.value) })
                }
              />
            </Field>
          </div>
        </section>
        <section className="settings-section">
          <div className="settings-label">
            <Settings2 size={20} />
            <h3>Appearance</h3>
            <p>A comfortable place for focused work.</p>
          </div>
          <div className="theme-options">
            {["dark", "light"].map((t) => (
              <button
                type="button"
                key={t}
                className={`theme-option ${draft.theme === t ? "selected" : ""}`}
                onClick={() => setDraft({ ...draft, theme: t })}
              >
                <div className={`theme-preview theme-preview-${t}`}>
                  <i />
                  <b />
                  <span />
                </div>
                {t === "dark" ? "Midnight" : "Daylight"}
                {draft.theme === t && <Check size={15} />}
              </button>
            ))}
          </div>
        </section>
        <div className="settings-footer">
          <Button
            onClick={async () => {
              const result = await action<{ path: string }>(
                "diagnostics.export",
              );
              if (result) setDiagnosticsPath(result.path);
            }}
            type="button"
          >
            <Download size={15} />
            Export diagnostics
          </Button>
          <Button type="submit" variant="default" loading={saving}>
            Save settings
          </Button>
        </div>
      </form>
      <ManagedRuntimePanel
        state={state}
        action={action}
        workspaceId={workspaceId}
        models={false}
      />
      {diagnosticsPath && (
        <p className="notice">
          Diagnostics saved to{" "}
          <code className="break-all">{diagnosticsPath}</code>
        </p>
      )}
      <ExecutionSettings action={action} />
      <p className="settings-footnote">
        Gemma Desktop is an independent application. Gemma is a model family
        from Google DeepMind.
      </p>
    </div>
  );
}

export function LabPage(props: PageProps) {
  return (
    <HarnessWorkbench {...props} compare={<ComparisonPage {...props} />} />
  );
}

function ComparisonPage({ state, action, workspaceId }: PageProps) {
  const [baseline, setBaseline] = useState(""),
    [candidate, setCandidate] = useState(""),
    [tasks, setTasks] = useState(""),
    [busy, setBusy] = useState(false),
    [selected, setSelected] = useState("");
  const selectedAgents = [baseline, candidate].map((id) =>
    state.agents.find((agent) => agent.id === id),
  );
  const nativeSelected = selectedAgents.some(
    (agent) =>
      (agent?.runtimeId ||
        state.settings.defaultCompletionRuntimeId ||
        "ollama-default") !== "ollama-default",
  );
  const readiness = selectedAgents
    .map((agent) =>
      modelReadiness(
        state.runtime,
        state.models,
        agent?.model || state.settings.defaultModel,
      ),
    )
    .find((result) => !result.ready);
  async function start(e: FormEvent) {
    e.preventDefault();
    if (nativeSelected || readiness) return;
    setBusy(true);
    await action("eval.start", {
      workspaceId,
      baselineAgentId: baseline,
      candidateAgentId: candidate,
      tasks: tasks
        .split("\n")
        .map((x) => x.trim())
        .filter(Boolean),
    });
    setBusy(false);
  }
  const experiment = state.experiments.find((e) => e.id === selected);
  return (
    <div className="page-scroll">
      <SectionHeader
        eyebrow="Experiment with evidence"
        title="Harness Lab"
        description="Compare agent configurations on repeatable tasks. Keep the model, budgets, and evaluation conditions visible."
      />
      <div className="lab-layout">
        <form className="panel form-stack" onSubmit={start}>
          <div className="row-title">
            <FlaskConical size={20} />
            <h3>New comparison</h3>
          </div>
          <div className="form-grid">
            <Field label="Baseline agent">
              <select
                required
                value={baseline}
                onChange={(e) => setBaseline(e.target.value)}
              >
                <option value="">Choose baseline</option>
                {state.agents.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="Candidate agent">
              <select
                required
                value={candidate}
                onChange={(e) => setCandidate(e.target.value)}
              >
                <option value="">Choose candidate</option>
                {state.agents.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
              </select>
            </Field>
          </div>
          <Field
            label="Evaluation tasks"
            hint="One task per line. Use repeatable tasks with an observable outcome."
          >
            <textarea
              required
              rows={6}
              value={tasks}
              onChange={(e) => setTasks(e.target.value)}
              placeholder="Describe a task to compare across both agents."
            />
          </Field>
          <div className="notice subdued">
            <Shield size={17} />
            <p>
              Both agents work from the same frozen text snapshot. Evaluation
              runs are read only, with no shell, MCP, or browser access.
            </p>
          </div>
          <Button
            type="submit"
            variant="default"
            disabled={
              !workspaceId ||
              !baseline ||
              !candidate ||
              baseline === candidate ||
              !tasks.trim() ||
              nativeSelected ||
              !!readiness
            }
            loading={busy}
          >
            <Play size={15} />
            Run comparison
          </Button>
          {nativeSelected ? (
            <p className="notice" role="status">
              Legacy read-only comparisons use external Ollama. Use Reliability
              for managed MLX comparisons.
            </p>
          ) : (
            readiness && (
              <p className="notice" role="status">
                {readiness.reason}
              </p>
            )
          )}
          {!workspaceId && (
            <p className="small muted">
              Select a workspace before starting an evaluation.
            </p>
          )}
        </form>
        <div className="panel">
          <h3>Experiment history</h3>
          {state.experiments.length ? (
            <div className="experiment-list">
              {state.experiments.map((e) => (
                <div key={e.id}>
                  <button onClick={() => setSelected(e.id)}>
                    <FlaskConical size={17} />
                    <span>
                      <strong>{new Date(e.createdAt).toLocaleString()}</strong>
                      <small>{friendlyStatus(e.status)}</small>
                    </span>
                    <ChevronRight size={15} />
                  </button>
                  {["queued", "running"].includes(e.status) && (
                    <Button
                      size="small"
                      onClick={() => action("eval.cancel", { id: e.id })}
                    >
                      <Square size={12} />
                      Stop
                    </Button>
                  )}
                </div>
              ))}
            </div>
          ) : (
            <Empty
              icon={<FlaskConical size={25} />}
              title="A baseline comes first"
              description="Run a comparison to start collecting evidence about your agent configurations."
            />
          )}
        </div>
      </div>
      <Modal
        open={!!experiment}
        onClose={() => setSelected("")}
        title="Experiment results"
        description={
          experiment
            ? `${friendlyStatus(experiment.status)} · ${new Date(experiment.createdAt).toLocaleString()}`
            : ""
        }
        wide
      >
        {experiment?.error && (
          <div className="inline-error">{experiment.error}</div>
        )}
        {experiment?.qualification && (
          <p className="notice subdued">{experiment.qualification}</p>
        )}
        {experiment?.inputDigest && (
          <div className="detail-list">
            <div>
              <span>Input fingerprint</span>
              <code className="break-all">{experiment.inputDigest}</code>
            </div>
          </div>
        )}
        <div className="evaluation-results">
          {experiment?.results?.length ? (
            experiment.results.map((result, index) => (
              <article
                className="panel evaluation-result"
                key={`${result.agentId}-${index}`}
              >
                <div className="row-title">
                  <h3>{result.agentName}</h3>
                  <span className="tag">{friendlyStatus(result.status)}</span>
                </div>
                <p className="evaluation-task">{result.task}</p>
                <div className="card-meta">
                  <span>{(result.durationMs / 1000).toFixed(1)} seconds</span>
                  <span>{result.toolCalls} tool calls</span>
                </div>
                {result.error && <p className="error-text">{result.error}</p>}
                <pre className="evaluation-content">
                  {result.content || "No response recorded."}
                </pre>
                <details>
                  <summary>Usage details</summary>
                  <JsonDetails value={result.usage} />
                </details>
              </article>
            ))
          ) : (
            <p className="muted">Results appear here as each task finishes.</p>
          )}
        </div>
      </Modal>
    </div>
  );
}
