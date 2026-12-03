import { useState, type FormEvent } from "react";
import { Bot, Plus, Trash2, Pencil, Shield } from "lucide-react";
import type { Agent } from "../types";
import { useConfirmation } from "../components/Confirmation";
import {
  DEFAULT_AGENT_TEMPERATURE,
  agentProfileDraft,
  agentSavePayload,
} from "../lib/agentProfile";
import { isCompletionModel } from "../lib/modelCapabilities";
import { completionModels } from "../lib/readiness";
import { providerName } from "../lib/managedRuntime";
import HarnessControls from "../components/HarnessControls";
import Capabilities, { CapabilitySelector } from "../Capabilities";
import { Button, Modal, Field, Empty, SectionHeader } from "../components/ui";
import type { PageProps } from "./shared";

export function AgentsPage({ state, action }: PageProps) {
  const confirmAction = useConfirmation();
  const [editing, setEditing] = useState<Partial<Agent> | null>(null),
    [saving, setSaving] = useState(false),
    [formError, setFormError] = useState("");
  function openEditor(agent: Partial<Agent>) {
    setFormError("");
    setEditing(agentProfileDraft(agent));
  }
  const agentModels = completionModels(
    state,
    editing?.runtimeId ||
      state.settings.defaultCompletionRuntimeId ||
      "ollama-default",
  );
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!editing) return;
    setFormError("");
    setSaving(true);
    try {
      if (
        !isCompletionModel(
          agentModels.find((m) => m.name === editing.model) || {
            name: editing.model || state.settings.defaultModel,
          },
        )
      )
        throw new Error(
          "Choose a local completion model for this agent. Embedding models build indexes and cannot answer chat requests.",
        );
      const runtimeId =
        editing.runtimeId ||
        state.settings.defaultCompletionRuntimeId ||
        "ollama-default";
      if (
        runtimeId !== "ollama-default" &&
        !agentModels.some(
          (model) =>
            model.name === (editing.model || state.settings.defaultModel) &&
            isCompletionModel(model),
        )
      )
        throw new Error(
          "Choose an installed completion model for this managed runtime.",
        );
      const r = await action("agent.save", agentSavePayload(editing));
      if (r !== undefined) setEditing(null);
    } catch (error) {
      setFormError(
        error instanceof Error ? error.message : "Could not save agent.",
      );
    } finally {
      setSaving(false);
    }
  }
  return (
    <div className="page-scroll">
      <SectionHeader
        eyebrow="A team shaped by you"
        title="Agents"
        description="Give each agent a purpose, a model, and clear boundaries."
        actions={
          <Button
            variant="default"
            onClick={() =>
              openEditor({
                name: "",
                instructions: "",
                model: state.settings.defaultModel,
                maxSteps: 40,
                mode: "approval",
              })
            }
          >
            <Plus size={16} />
            New agent
          </Button>
        }
      />
      {state.agents.length ? (
        <div className="card-grid">
          {state.agents.map((a) => (
            <article className="entity-card" key={a.id}>
              <div className="entity-top">
                <span className="entity-icon">
                  <Bot size={22} />
                </span>
                <div className="row-actions">
                  <Button
                    size="icon"
                    variant="ghost"
                    onClick={() => openEditor(a)}
                    aria-label={`Edit ${a.name}`}
                  >
                    <Pencil size={15} />
                  </Button>
                  <Button
                    size="icon"
                    variant="ghost"
                    onClick={async () => {
                      if (
                        await confirmAction({
                          title: "Delete agent?",
                          description: `Delete “${a.name}” from your agent configurations?`,
                          confirmLabel: "Delete agent",
                          danger: true,
                        })
                      )
                        await action("agent.delete", { id: a.id });
                    }}
                    aria-label={`Delete ${a.name}`}
                  >
                    <Trash2 size={15} />
                  </Button>
                </div>
              </div>
              <h3>{a.name}</h3>
              <p className="clamp-three">
                {a.instructions || "No instructions supplied."}
              </p>
              <div className="card-meta">
                <span>{a.model || "Default model"}</span>
                <span>{a.maxSteps} steps</span>
              </div>
              <div className="card-footer">
                <Shield size={13} />
                {a.mode === "read-only" ? "Read only" : "Approval required"}
              </div>
            </article>
          ))}
        </div>
      ) : (
        <Empty
          icon={<Bot size={32} />}
          title="Specialists for the way you work"
          description="Create an agent for code review, research, writing, or a task you repeat. Its instructions and execution limits stay visible."
          action={
            <Button
              onClick={() =>
                openEditor({
                  name: "",
                  instructions: "",
                  model: state.settings.defaultModel,
                  maxSteps: 40,
                  mode: "approval",
                })
              }
            >
              <Plus size={15} />
              Create your first agent
            </Button>
          }
        />
      )}
      <Capabilities state={state} action={action} />
      <Modal
        open={!!editing}
        onClose={() => setEditing(null)}
        title={editing?.id ? "Edit agent" : "Create an agent"}
        description="Instructions guide the agent. Application permissions always remain in force."
      >
        <form className="form-stack" onSubmit={submit}>
          <Field label="Name">
            <input
              required
              value={editing?.name || ""}
              onChange={(e) => setEditing({ ...editing, name: e.target.value })}
              placeholder="Code reviewer"
              autoFocus
            />
          </Field>
          <Field label="Instructions">
            <textarea
              required
              rows={6}
              value={editing?.instructions || ""}
              onChange={(e) =>
                setEditing({ ...editing, instructions: e.target.value })
              }
              placeholder="Describe what this agent should do, how it should work, and what a successful result looks like."
            />
          </Field>
          <div className="form-grid">
            <Field label="Completion runtime">
              <select
                value={editing?.runtimeId || ""}
                onChange={(event) =>
                  setEditing({
                    ...editing,
                    runtimeId: event.target.value,
                    model: event.target.value
                      ? completionModels(state, event.target.value).filter(
                          isCompletionModel,
                        )[0]?.name || ""
                      : "",
                  })
                }
              >
                <option value="">Application default</option>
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
                {editing?.runtimeId &&
                  editing.runtimeId !== "ollama-default" &&
                  !state.managedRuntime?.catalog.some(
                    (build) => build.id === editing.runtimeId,
                  ) && (
                    <option value={editing.runtimeId}>
                      {editing.runtimeId} (unavailable)
                    </option>
                  )}
              </select>
            </Field>
            <Field label="Model">
              <select
                value={editing?.model || ""}
                onChange={(e) =>
                  setEditing({ ...editing, model: e.target.value })
                }
              >
                <option value="">Application default</option>
                {agentModels.filter(isCompletionModel).map((m) => (
                  <option key={m.name}>{m.name}</option>
                ))}
                {editing?.model &&
                  !agentModels.some(
                    (m) => m.name === editing.model && isCompletionModel(m),
                  ) && (
                    <option
                      disabled={agentModels.some(
                        (m) =>
                          m.name === editing.model && !isCompletionModel(m),
                      )}
                    >
                      {editing.model}
                    </option>
                  )}
              </select>
            </Field>
            <Field label="Maximum steps">
              <input
                type="number"
                min={1}
                max={100}
                value={editing?.maxSteps ?? 24}
                onChange={(e) =>
                  setEditing({ ...editing, maxSteps: Number(e.target.value) })
                }
              />
            </Field>
          </div>
          <div className="form-grid">
            <Field
              label="Thinking"
              hint="Model default preserves the runtime setting. Support depends on the selected model."
            >
              <select
                value={editing?.thinking ?? "auto"}
                onChange={(e) =>
                  setEditing({
                    ...editing,
                    thinking: e.target.value as Agent["thinking"],
                  })
                }
              >
                <option value="auto">Model default</option>
                <option value="on">On</option>
                <option value="off">Off</option>
              </select>
            </Field>
            <Field
              label="Response token limit"
              hint="Includes thinking when supported by the model. Reaching the limit stops the run as incomplete."
            >
              <input
                type="number"
                required
                min={256}
                max={32768}
                step={1}
                value={
                  Number.isNaN(editing?.maxOutputTokens)
                    ? ""
                    : (editing?.maxOutputTokens ?? 8192)
                }
                onChange={(e) =>
                  setEditing({
                    ...editing,
                    maxOutputTokens: e.target.valueAsNumber,
                  })
                }
              />
            </Field>
          </div>
          <div className="form-grid">
            <Field
              label="Temperature"
              hint="Controls sampling variation. Use the model publisher’s recommendation when available."
            >
              <input
                type="number"
                required
                min={0}
                max={2}
                step={0.1}
                value={
                  Number.isNaN(editing?.temperature)
                    ? ""
                    : (editing?.temperature ?? DEFAULT_AGENT_TEMPERATURE)
                }
                onChange={(e) =>
                  setEditing({
                    ...editing,
                    temperature: e.target.valueAsNumber,
                  })
                }
              />
            </Field>
            <Field label="Execution mode">
              <select
                value={editing?.mode || "approval"}
                onChange={(e) =>
                  setEditing({ ...editing, mode: e.target.value })
                }
              >
                <option value="approval">Ask before changes</option>
                <option value="read-only">Read only</option>
              </select>
            </Field>
          </div>
          <CapabilitySelector
            value={editing?.capabilityProfileId}
            onChange={(id) =>
              setEditing({ ...editing, capabilityProfileId: id })
            }
            refreshKey={editing ? 1 : 0}
          />
          <HarnessControls agent={editing || {}} onChange={setEditing} />
          {formError && <p role="alert">{formError}</p>}
          <div className="modal-actions">
            <Button type="button" onClick={() => setEditing(null)}>
              Cancel
            </Button>
            <Button variant="default" loading={saving} type="submit">
              Save agent
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
