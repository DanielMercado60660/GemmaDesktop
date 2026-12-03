import { useState } from "react";
import {
  Trash2,
  ArrowDownToLine,
  RefreshCw,
  Cpu,
  Download,
  AlertTriangle,
  Check,
} from "lucide-react";
import { useConfirmation } from "../components/Confirmation";
import { modelMemoryGuidance } from "../lib/runtimeMetrics";
import { pullJobState, pullJobFinished } from "../lib/modelDownloads";
import { isCompletionModel } from "../lib/modelCapabilities";
import ManagedRuntimePanel from "../components/ManagedRuntimePanel";
import { Button, Empty, SectionHeader, Stat, formatBytes, friendlyStatus } from "../components/ui";
import type { PageProps } from "./shared";

export function ModelsPage({ state, action, workspaceId }: PageProps) {
  const confirmAction = useConfirmation();
  const [name, setName] = useState("gemma4:12b-mlx"),
    [busy, setBusy] = useState("");
  async function perform(method: string, params?: unknown) {
    setBusy(`${method}:${JSON.stringify(params)}`);
    await action(method, params);
    setBusy("");
  }
  const pulls = (
    Array.isArray(state.runtime.pulls) ? state.runtime.pulls : []
  ).filter((p) => pullJobState(p) !== "success");
  const externalDefault =
    !state.settings.defaultCompletionRuntimeId ||
    state.settings.defaultCompletionRuntimeId === "ollama-default";
  return (
    <div className="page-scroll">
      <SectionHeader
        eyebrow="Intelligence on your Mac"
        title="Models"
        description="Choose the model that fits your work. Your local runtime does the heavy lifting."
        actions={
          <Button
            onClick={() => perform("model.refresh")}
            loading={busy === "model.refresh:undefined"}
          >
            <RefreshCw size={15} />
            Refresh
          </Button>
        }
      />
      <ManagedRuntimePanel
        state={state}
        action={action}
        workspaceId={workspaceId}
      />
      <div className="stats-grid">
        <Stat
          label="External runtime"
          value={state.runtime.available ? "Ollama" : "Unavailable"}
          detail={
            state.runtime.version
              ? `Version ${state.runtime.version}`
              : state.runtime.error || "Set up your runtime in Settings"
          }
        />
        <Stat
          label="Installed models"
          value={state.models.length}
          detail={
            state.runtime.modelStore ||
            "Managed by your external Ollama installation"
          }
        />
        <Stat
          label="Host memory capacity"
          value={formatBytes(state.runtime.memoryBytes)}
          detail="Total capacity, not current utilization"
        />
      </div>
      {!state.runtime.available && (
        <div className="notice">
          <AlertTriangle size={18} />
          <div>
            <strong>Ollama needs your attention</strong>
            <p>
              {state.runtime.error ||
                `Gemma Desktop could not reach ${state.settings.ollamaUrl}. Start Ollama and refresh, or update the address in Settings.`}
            </p>
          </div>
        </div>
      )}
      <div className="download-box">
        <div>
          <div className="row-title">
            <ArrowDownToLine size={18} />
            <h3>Add an Ollama model</h3>
          </div>
          <p>
            Download a model by its Ollama tag. Storage and memory needs depend
            on the model and context.
          </p>
        </div>
        <form
          className="inline-form"
          onSubmit={(e) => {
            e.preventDefault();
            void perform("model.pull", { name });
          }}
        >
          <input
            aria-label="Ollama model tag"
            list="model-tags"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="gemma4:12b-mlx"
            required
          />
          <datalist id="model-tags">
            {[
              "gemma4:e2b-mlx",
              "gemma4:e4b-mlx",
              "gemma4:12b-mlx",
              "gemma4:26b-mlx",
              "gemma4:31b-mlx",
            ].map((x) => (
              <option key={x}>{x}</option>
            ))}
          </datalist>
          <Button
            variant="default"
            disabled={!state.runtime.available || !name.trim()}
            loading={busy.startsWith("model.pull")}
            type="submit"
          >
            <Download size={15} />
            Download
          </Button>
        </form>
      </div>
      {pulls.map((p, i) => (
        <div className="pull-row" key={p.name || p.model || i}>
          <div>
            <strong>{p.name || p.model || "Model download"}</strong>
            <span role="status">
              {pullJobFinished(p)
                ? `${friendlyStatus(pullJobState(p))}${p.error ? `: ${p.error}` : ""}`
                : p.status || "Downloading"}
            </span>
          </div>
          {p.total ? (
            <>
              <progress value={p.completed || 0} max={p.total} />
              <small>
                {formatBytes(p.completed)} / {formatBytes(p.total)}
              </small>
            </>
          ) : p.error || pullJobFinished(p) ? null : (
            <span className="muted">Preparing download</span>
          )}
          {pullJobFinished(p) ? (
            <Button
              size="small"
              disabled={
                !!busy || !state.runtime.available || !(p.name || p.model)
              }
              onClick={() => perform("model.pull", { name: p.name || p.model })}
            >
              Retry download
            </Button>
          ) : (
            <Button
              size="small"
              disabled={!!busy}
              onClick={() =>
                perform("model.cancelPull", { name: p.name || p.model })
              }
            >
              Cancel
            </Button>
          )}
        </div>
      ))}
      <div className="list-heading">
        <h2>Your Ollama library</h2>
        <span>{state.models.length} models</span>
      </div>
      {state.models.length ? (
        <div className="model-list">
          {state.models.map((m) => (
            <article className="model-card" key={m.name}>
              <span className="model-symbol">
                <Cpu size={24} />
              </span>
              <div className="model-info">
                <div className="row-title">
                  <h3>{m.name}</h3>
                  {externalDefault &&
                    m.name === state.settings.defaultModel && (
                      <span className="tag accent">Default</span>
                    )}
                  {m.loaded && <span className="tag">Loaded</span>}
                  {m.remote && <span className="tag">Remote</span>}
                </div>
                <p>
                  {[
                    m.parameterSize,
                    m.quantization,
                    m.runner,
                    formatBytes(m.size),
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </p>
                <div className="capabilities">
                  {m.capabilities?.map((c) => (
                    <span key={c}>{c}</span>
                  ))}
                </div>
                {modelMemoryGuidance(m.size, state.runtime.memoryBytes) && (
                  <p className="model-memory-guidance">
                    {modelMemoryGuidance(m.size, state.runtime.memoryBytes)}
                  </p>
                )}
              </div>
              <div className="row-actions">
                <Button
                  size="small"
                  disabled={
                    (externalDefault &&
                      m.name === state.settings.defaultModel) ||
                    !isCompletionModel(m)
                  }
                  title={
                    !isCompletionModel(m)
                      ? "Only local completion models can be used for chat. Embedding models are used for indexing."
                      : undefined
                  }
                  onClick={() =>
                    perform("settings.save", {
                      defaultModel: m.name,
                      defaultCompletionRuntimeId: "ollama-default",
                    })
                  }
                >
                  {externalDefault && m.name === state.settings.defaultModel ? (
                    <Check size={13} />
                  ) : null}
                  {isCompletionModel(m)
                    ? "Use model"
                    : m.remote
                      ? "Remote model"
                      : "Embedding model"}
                </Button>
                <Button
                  size="small"
                  disabled={
                    !!m.remote || !!busy || (!m.loaded && !isCompletionModel(m))
                  }
                  title={
                    !m.loaded && !isCompletionModel(m)
                      ? "The encoder loads when an indexing or retrieval job needs it."
                      : undefined
                  }
                  onClick={() =>
                    perform(m.loaded ? "model.unload" : "model.load", {
                      name: m.name,
                    })
                  }
                >
                  {m.loaded
                    ? "Unload"
                    : !isCompletionModel(m) && !m.remote
                      ? "Loads on demand"
                      : "Load"}
                </Button>
                <Button
                  size="icon"
                  variant="ghost"
                  aria-label={`Delete ${m.name}`}
                  onClick={async () => {
                    if (
                      await confirmAction({
                        title: "Delete local model?",
                        description: `Delete “${m.name}” from local model storage? You can download it again.`,
                        confirmLabel: "Delete model",
                        danger: true,
                      })
                    )
                      await perform("model.delete", { name: m.name });
                  }}
                >
                  <Trash2 size={15} />
                </Button>
              </div>
            </article>
          ))}
        </div>
      ) : (
        <Empty
          icon={<Cpu size={30} />}
          title="Make room for your first model"
          description="Start with a model that suits your Mac. Download progress and installed models will appear here."
        />
      )}
    </div>
  );
}
