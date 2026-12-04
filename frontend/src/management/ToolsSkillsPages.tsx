import { useState, type FormEvent } from "react";
import {
  Plus,
  Trash2,
  Pencil,
  Plug,
  BookOpen,
  ChevronRight,
  Shield,
} from "lucide-react";
import type { MCPServer } from "../types";
import { useConfirmation } from "../components/Confirmation";
import MCPSignIn from "../components/MCPSignIn";
import SkillDrafts from "../components/SkillDrafts";
import {
  Button,
  Modal,
  Field,
  Empty,
  SectionHeader,
  formatBytes,
} from "../components/ui";
import { JsonDetails, type PageProps } from "./shared";

export function ToolsPage({ state, action, workspaceId }: PageProps) {
  const confirmAction = useConfirmation();
  const [editing, setEditing] = useState<Partial<MCPServer> | null>(null),
    [args, setArgs] = useState(""),
    [oauthScopes, setOAuthScopes] = useState(""),
    [saving, setSaving] = useState(false),
    [expanded, setExpanded] = useState("");
  async function submit(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    const r = await action("mcp.save", {
      ...editing,
      args: args.split("\n").filter(Boolean),
    });
    setSaving(false);
    if (r !== undefined) setEditing(null);
  }
  return (
    <div className="page-scroll">
      <SectionHeader
        eyebrow="Extend what Gemma can do"
        title="Tools & connections"
        description="Connect MCP servers with explicit configuration and scoped execution."
        actions={
          <Button
            variant="default"
            onClick={() => {
              setEditing({
                name: "",
                transport: "stdio",
                command: "",
                url: "",
                enabled: true,
              });
              setArgs("");
              setOAuthScopes("");
            }}
          >
            <Plus size={15} />
            Add MCP server
          </Button>
        }
      />
      <div className="notice subdued">
        <Shield size={18} />
        <p>
          Server tools use the same approval rules as built-in tools. A server’s
          description never grants it access to your files or credentials.
        </p>
      </div>
      {state.tools.length ? (
        <div className="stack-list">
          {state.tools.map((s) => (
            <article className="connection-card" key={s.id}>
              <div className="connection-main">
                <span className="entity-icon">
                  <Plug size={21} />
                </span>
                <div className="flex-1">
                  <div className="row-title">
                    <h3>{s.name}</h3>
                    <span className="tag">{s.status || "Not connected"}</span>
                  </div>
                  <p className="mono small">
                    {s.transport === "stdio"
                      ? [s.command, ...(s.args || [])].join(" ")
                      : s.url}
                  </p>
                  {s.error && <p className="error-text">{s.error}</p>}
                </div>
                <div className="row-actions">
                  <Button
                    size="small"
                    disabled={!workspaceId}
                    title={
                      !workspaceId
                        ? "Select a workspace to connect this server"
                        : undefined
                    }
                    onClick={() =>
                      action("mcp.connect", { id: s.id, workspaceId })
                    }
                  >
                    Connect
                  </Button>
                  <Button
                    size="icon"
                    variant="ghost"
                    aria-label={`Edit ${s.name}`}
                    onClick={() => {
                      setEditing({ ...s });
                      setArgs(s.args?.join("\n") || "");
                      setOAuthScopes(s.oauth?.scopes.join(" ") || "");
                    }}
                  >
                    <Pencil size={15} />
                  </Button>
                  <Button
                    size="icon"
                    variant="ghost"
                    aria-label={`Delete ${s.name}`}
                    onClick={async () => {
                      if (
                        await confirmAction({
                          title: "Remove MCP server?",
                          description: `Remove the saved connection for “${s.name}”?`,
                          confirmLabel: "Remove server",
                          danger: true,
                        })
                      )
                        await action("mcp.delete", { id: s.id });
                    }}
                  >
                    <Trash2 size={15} />
                  </Button>
                </div>
              </div>
              {s.oauth && <MCPSignIn id={s.id} action={action} />}
              <button
                className="expand-tools"
                onClick={() => setExpanded(expanded === s.id ? "" : s.id)}
              >
                <ChevronRight
                  size={13}
                  className={expanded === s.id ? "rotated" : ""}
                />
                {s.tools?.length || 0} discovered tools
              </button>
              {expanded === s.id && (
                <div className="discovered-tools">
                  {s.tools?.length ? (
                    s.tools.map((t) => (
                      <div key={t.name}>
                        <strong className="mono">{t.name}</strong>
                        <p>{t.description || "No description provided."}</p>
                        <details>
                          <summary>Input schema</summary>
                          <JsonDetails value={t.inputSchema} />
                        </details>
                      </div>
                    ))
                  ) : (
                    <p className="muted">
                      Connect this server to discover its tools.
                    </p>
                  )}
                </div>
              )}
            </article>
          ))}
        </div>
      ) : (
        <Empty
          icon={<Plug size={30} />}
          title="Bring your tools into the workspace"
          description="Add a local or remote MCP server. Its discovered tools and connection errors will be shown here."
        />
      )}
      <Modal
        open={!!editing}
        onClose={() => setEditing(null)}
        title={editing?.id ? "Edit MCP server" : "Add MCP server"}
        description="Local servers are executable programs. Their launch remains subject to the application’s execution policy."
      >
        <form className="form-stack" onSubmit={submit}>
          <Field label="Name">
            <input
              required
              value={editing?.name || ""}
              onChange={(e) => setEditing({ ...editing, name: e.target.value })}
              placeholder="Research tools"
            />
          </Field>
          <Field label="Transport">
            <select
              value={editing?.transport || "stdio"}
              onChange={(e) =>
                setEditing({ ...editing, transport: e.target.value })
              }
            >
              <option value="stdio">Local process · stdio</option>
              <option value="http">Remote · Streamable HTTP</option>
            </select>
          </Field>
          {editing?.transport === "stdio" ? (
            <>
              <Field label="Executable">
                <input
                  required
                  value={editing?.command || ""}
                  onChange={(e) =>
                    setEditing({ ...editing, command: e.target.value })
                  }
                  placeholder="/absolute/path/to/server"
                />
              </Field>
              <Field
                label="Arguments"
                hint="One argument per line. Shell expansion is not used."
              >
                <textarea
                  rows={3}
                  value={args}
                  onChange={(e) => setArgs(e.target.value)}
                />
              </Field>
            </>
          ) : (
            <Field label="Server URL">
              <input
                required
                type="url"
                value={editing?.url || ""}
                onChange={(e) =>
                  setEditing({ ...editing, url: e.target.value })
                }
                placeholder="https://example.com/mcp"
              />
            </Field>
          )}
          {editing?.transport !== "stdio" && (
            <>
              <label className="checkbox-label">
                <input
                  type="checkbox"
                  checked={!!editing?.oauth}
                  onChange={(e) =>
                    setEditing({
                      ...editing,
                      oauth: e.target.checked
                        ? {
                            issuer: "",
                            authorizationEndpoint: "",
                            tokenEndpoint: "",
                            clientId: "",
                            scopes: [],
                          }
                        : undefined,
                    })
                  }
                />
                Use OAuth sign-in
              </label>
              {editing?.oauth && (
                <fieldset className="capability-options">
                  <legend>Public OAuth client</legend>
                  <p className="small muted">
                    Use your provider’s registered public-client configuration.
                    Tokens are kept in macOS Keychain; no client secret is
                    stored here.
                  </p>
                  {(
                    [
                      ["issuer", "Issuer URL"],
                      ["authorizationEndpoint", "Authorization endpoint"],
                      ["tokenEndpoint", "Token endpoint"],
                      ["clientId", "Client ID"],
                    ] as const
                  ).map(([key, label]) => (
                    <Field key={key} label={label}>
                      <input
                        required
                        type={key === "clientId" ? "text" : "url"}
                        value={editing.oauth![key]}
                        onChange={(e) =>
                          setEditing({
                            ...editing,
                            oauth: { ...editing.oauth!, [key]: e.target.value },
                          })
                        }
                      />
                    </Field>
                  ))}
                  <Field
                    label="Scopes"
                    hint="Separate scope names with spaces."
                  >
                    <input
                      value={oauthScopes}
                      onChange={(e) => {
                        setOAuthScopes(e.target.value);
                        setEditing({
                          ...editing,
                          oauth: {
                            ...editing.oauth!,
                            scopes: e.target.value.split(/\s+/).filter(Boolean),
                          },
                        });
                      }}
                    />
                  </Field>
                </fieldset>
              )}
            </>
          )}
          <label className="checkbox-label">
            <input
              type="checkbox"
              checked={editing?.enabled ?? true}
              onChange={(e) =>
                setEditing({ ...editing, enabled: e.target.checked })
              }
            />
            Enable server
          </label>
          <div className="modal-actions">
            <Button type="button" onClick={() => setEditing(null)}>
              Cancel
            </Button>
            <Button type="submit" variant="default" loading={saving}>
              Save server
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  );
}

export function SkillsPage({ state, action }: PageProps) {
  const confirmAction = useConfirmation();
  const [path, setPath] = useState(""),
    [busy, setBusy] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    const r = await action("skill.import", { path });
    setBusy(false);
    if (r !== undefined) setPath("");
  }
  return (
    <div className="page-scroll">
      <SectionHeader
        eyebrow="Knowledge you can reuse"
        title="Skills"
        description="Reusable instructions for the work you do often. Review the source before adding it to your agents."
      />
      <form className="download-box" onSubmit={submit}>
        <div>
          <h3>Import a complete skill package</h3>
          <p>Choose a local skill directory or SKILL.md path.</p>
        </div>
        <div className="inline-form">
          <input
            aria-label="Skill path"
            required
            value={path}
            onChange={(e) => setPath(e.target.value)}
            placeholder="/path/to/skill"
          />
          <Button type="submit" variant="default" loading={busy}>
            <Plus size={15} />
            Import skill
          </Button>
        </div>
      </form>
      <SkillDrafts skills={state.skills} action={action} />
      {state.skills.length ? (
        <div className="card-grid">
          {state.skills.map((s) => (
            <article key={s.id} className="entity-card">
              <div className="entity-top">
                <span className="entity-icon">
                  <BookOpen size={22} />
                </span>
                <Button
                  size="icon"
                  variant="ghost"
                  aria-label={`Remove ${s.name}`}
                  onClick={async () => {
                    if (
                      await confirmAction({
                        title: "Remove skill?",
                        description: `Remove “${s.name}” from Gemma Desktop?`,
                        confirmLabel: "Remove skill",
                        danger: true,
                      })
                    )
                      await action("skill.delete", { id: s.id });
                  }}
                >
                  <Trash2 size={15} />
                </Button>
              </div>
              <h3>{s.name}</h3>
              <p>{s.description || "No description supplied."}</p>
              <small className="mono break-all">{s.path}</small>
              {s.digest && (
                <small className="mono break-all">
                  Version {s.digest.slice(0, 20)}
                </small>
              )}
              {s.files && (
                <p className="small muted">
                  {s.files.length} immutable files · {formatBytes(s.bytes)}
                </p>
              )}
            </article>
          ))}
        </div>
      ) : (
        <Empty
          icon={<BookOpen size={30} />}
          title="Build a library of ways to work"
          description="Skills can provide instructions and resources. They cannot change application permissions."
        />
      )}
    </div>
  );
}
