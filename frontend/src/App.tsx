import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useRef,
  useState,
  useMemo,
  memo,
  type CSSProperties,
  type PointerEvent,
} from "react";
import {
  ArrowUp,
  ArrowUpRight,
  Paperclip,
  FolderOpen,
  Plus,
  MessageSquare,
  Bot,
  Waypoints,
  Cpu,
  Plug,
  FileBox,
  Settings2,
  PanelRight,
  PanelLeft,
  ChevronDown,
  ChevronRight,
  Search,
  X,
  FileCode2,
  FileSearch,
  BookmarkPlus,
  GitFork,
  Brain,
  TerminalSquare,
  GitCompareArrows,
  Activity,
  Check,
  Clock3,
  AlertTriangle,
  ShieldCheck,
  Square,
  LoaderCircle,
  BookOpen,
  FlaskConical,
  RefreshCw,
  Copy,
  Trash2,
  Play,
  Film,
  ListChecks,
} from "lucide-react";
import { api } from "./bridge";
import { Orb, SafeMarkdown } from "./components/ChatPrimitives";
import ArtifactReview, { type ReviewInput } from "./components/ArtifactReview";
import ChatModelPicker from "./components/ChatModelPicker";
import ConversationArtifacts from "./components/ConversationArtifacts";
import { artifactsForConversation } from "./lib/artifactPreview";
import {
  createRefreshCoordinator,
  cacheSession,
  refreshDelay,
  currentRun,
  eventStatus,
  mergeEvents,
  mergeSessionPage,
  prependMessages,
  type OlderMessagesPage,
  type SessionHistory,
  type SessionPage,
  restoreSelection,
  streamedOutput,
  savedMessageOutcome,
} from "./lib/conversation";
import { modelMemoryGuidance, runMetrics } from "./lib/runtimeMetrics";
import { isCompletionModel } from "./lib/modelCapabilities";
import {
  completionReadiness,
  completionModels,
  completionProfile,
} from "./lib/readiness";
import { managedJobFinished } from "./lib/managedRuntime";
import { pullJobFinished } from "./lib/modelDownloads";
import { subscribeLiveEvents } from "./lib/liveEvents";
import {
  normalizeState,
  applyStateRefresh,
  type StateRefreshPage,
} from "./lib/stateRefresh";
import TabList from "./components/TabList";
import {
  createComposerStore,
  submitDraft,
  type StoredDraft,
  type ComposerSelection,
} from "./lib/composer";
import { checkContract, parseCheckCommand } from "./lib/checkCommand";
import RunReceipt from "./components/RunReceipt";
import RunVerification from "./components/RunVerification";
import RunGraph from "./components/RunGraph";
import RunContext from "./components/RunContext";
import { useConfirmation } from "./components/Confirmation";
import { confirmUnchanged } from "./lib/confirmation";
import {
  emptyState,
  activeStatuses,
  type State,
  type Session,
  type ChatModelPreference,
  type Message,
  type Event,
  type Approval,
  type Run,
  type Artifact,
} from "./types";
import TurnSkillPicker, { type TurnSkill } from "./components/TurnSkillPicker";
import RunTuning from "./components/RunTuning";
import WorkspaceRestore from "./components/WorkspaceRestore";
import {
  Button,
  Modal,
  Field,
  cn,
  friendlyStatus,
  formatBytes,
} from "./components/ui";
import {
  AgentsPage,
  ModelsPage,
  ToolsPage,
  SkillsPage,
  ArtifactsPage,
  SettingsPage,
  LabPage,
  type Action,
} from "./Management";
const FilePane = lazy(() => import("./components/FilePane"));
const TerminalPane = lazy(() => import("./components/TerminalPane"));
const Workflows = lazy(() => import("./Workflows"));
const VideoPane = lazy(() => import("./components/VideoPane"));
const MemoryPane = lazy(() => import("./components/MemoryPane"));
type View =
  | "chat"
  | "agents"
  | "workflows"
  | "models"
  | "tools"
  | "skills"
  | "artifacts"
  | "settings"
  | "lab";
type WorkTab = "chat" | "files" | "changes" | "terminal" | "video" | "memory";
const navigation: [View, string, typeof Bot][] = [
  ["chat", "Chats", MessageSquare],
  ["agents", "Agents", Bot],
  ["workflows", "Workflows", Waypoints],
  ["models", "Models", Cpu],
  ["tools", "Tools", Plug],
  ["skills", "Skills", BookOpen],
  ["artifacts", "Artifacts", FileBox],
];
// The check command is a per-workspace convenience; storage may be
// unavailable, so the composer state stays authoritative for this window.
const checkStorageKey = (workspaceId: string) =>
  `gemma.checkCommand.${workspaceId}`;
function storedCheckCommand(workspaceId: string) {
  if (!workspaceId) return "";
  try {
    return localStorage.getItem(checkStorageKey(workspaceId)) || "";
  } catch {
    return "";
  }
}
function storeCheckCommand(workspaceId: string, text: string) {
  if (!workspaceId) return;
  try {
    if (text.trim()) localStorage.setItem(checkStorageKey(workspaceId), text);
    else localStorage.removeItem(checkStorageKey(workspaceId));
  } catch {
    /* The command still applies to this window. */
  }
}
function statusIcon(s: string) {
  return s === "completed" ? (
    <Check size={14} />
  ) : s === "failed" || s === "interrupted" ? (
    <AlertTriangle size={14} />
  ) : s === "waiting_approval" || s === "approval_requested" ? (
    <ShieldCheck size={14} />
  ) : s === "running" || s === "cancelling" ? (
    <LoaderCircle size={14} className="spin" />
  ) : (
    <Clock3 size={14} />
  );
}
function SavedMessageOutcome({
  message,
  run,
}: {
  message: Message;
  run?: Run;
}) {
  const outcome = savedMessageOutcome(message, run);
  if (!outcome) return null;
  return (
    <div className="notice error" role="note">
      <AlertTriangle size={16} aria-hidden="true" />
      <div>
        <strong>{outcome.label}</strong>
        <p>{outcome.detail}</p>
      </div>
    </div>
  );
}
function RunModelLabel({ run }: { run?: Run }) {
  return run?.model ? (
    <span className="muted small" title="Model recorded for this run">
      Run model: {run.model}
    </span>
  ) : null;
}
const ActivityEvent = memo(function ActivityEvent({
  event: e,
}: {
  event: Event;
}) {
  const [open, setOpen] = useState(false);
  const outcome = eventStatus(e);
  const failed = outcome === "failed" || outcome === "interrupted";
  const dataError =
    e.data && typeof e.data === "object" && "error" in e.data
      ? String(e.data.error)
      : "";
  const summary = dataError || e.detail;
  return (
    <details
      className={`event-item event-${e.type} ${failed ? "event-failure" : ""}`}
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary>
        <span className="event-symbol">
          {outcome ? statusIcon(outcome) : <Activity size={14} />}
        </span>
        <span>
          <strong>
            {e.type === "approval"
              ? "Approval requested"
              : e.title || e.tool || e.type.replaceAll("_", " ")}
          </strong>
          {outcome && e.type !== "approval" && (
            <span className="event-outcome">{friendlyStatus(outcome)}</span>
          )}
          {summary && (
            <small>
              {summary.length > 120 ? summary.slice(0, 120) + "…" : summary}
            </small>
          )}
        </span>
        <ChevronRight size={13} />
      </summary>
      {open && (
        <div className="event-detail">
          {e.detail && <pre>{e.detail}</pre>}
          {e.data !== undefined && (
            <details>
              <summary>Structured tool details</summary>
              <pre>
                {typeof e.data === "string"
                  ? e.data
                  : JSON.stringify(e.data, null, 2)}
              </pre>
            </details>
          )}
          {!e.detail && e.data === undefined && (
            <p className="muted small">No additional detail was recorded.</p>
          )}
          <time className="muted small">
            {new Date(e.createdAt).toLocaleString()}
          </time>
        </div>
      )}
    </details>
  );
});
function EventList({
  events,
  compact = false,
}: {
  events: Event[];
  compact?: boolean;
}) {
  const [visible, setVisible] = useState(100);
  const entries = events.filter(
    (e) =>
      ![
        "text",
        "thinking",
        "adk_event",
        "generation_metrics",
        "token_accounting",
        "context_prepared",
      ].includes(e.type),
  );
  return (
    <div className={cn("event-list", compact && "compact")}>
      {entries.length > visible && (
        <Button
          size="small"
          variant="ghost"
          onClick={() => setVisible((count) => count + 100)}
        >
          Show earlier activity ({entries.length - visible})
        </Button>
      )}
      {entries.slice(-visible).map((e) => (
        <ActivityEvent key={e.id || e.seq} event={e} />
      ))}
      {!entries.length && (
        <p className="muted small">
          Tool calls and task progress will appear here.
        </p>
      )}
    </div>
  );
}
function ApprovalCard({
  approval,
  action,
}: {
  approval: Approval;
  action: Action;
}) {
  const [busy, setBusy] = useState(false);
  async function respond(allow: boolean, scope?: string) {
    setBusy(true);
    await action("approval.respond", {
      id: approval.id,
      allow,
      ...(scope ? { scope } : {}),
    });
    setBusy(false);
  }
  const argObj =
    typeof approval.arguments === "object" && approval.arguments !== null
      ? (approval.arguments as Record<string, unknown>)
      : null;
  const canScopeReadonlyCmd =
    approval.tool === "run_command" && argObj?.readOnly === true;
  const canScopeFile =
    (approval.tool === "edit_file" || approval.tool === "write_file") &&
    typeof argObj?.path === "string" &&
    argObj.path.length > 0;
  return (
    <div className="approval-card">
      <div className="approval-title">
        <ShieldCheck size={20} />
        <div>
          <strong>Your approval is needed</strong>
          <span>{approval.tool}</span>
        </div>
      </div>
      <p>{approval.reason}</p>
      <pre>
        {typeof approval.arguments === "string"
          ? approval.arguments
          : JSON.stringify(approval.arguments, null, 2)}
      </pre>
      <div className="approval-actions">
        <Button onClick={() => respond(false)} disabled={busy}>
          Deny
        </Button>
        {canScopeReadonlyCmd && (
          <Button
            onClick={() => respond(true, "run_readonly_command")}
            disabled={busy}
          >
            Allow read-only commands in run
          </Button>
        )}
        {canScopeFile && (
          <Button onClick={() => respond(true, "run_file")} disabled={busy}>
            Allow edits to file in run
          </Button>
        )}
        <Button variant="default" onClick={() => respond(true)} loading={busy}>
          <Check size={14} />
          Approve this action
        </Button>
      </div>
    </div>
  );
}
function ResizeHandle({
  value,
  onChange,
  min,
  max,
  reverse = false,
  label,
}: {
  value: number;
  onChange: (v: number) => void;
  min: number;
  max: number;
  reverse?: boolean;
  label: string;
}) {
  function start(e: PointerEvent) {
    e.preventDefault();
    const x = e.clientX;
    const move = (event: globalThis.PointerEvent) =>
      onChange(
        Math.min(
          max,
          Math.max(min, value + (event.clientX - x) * (reverse ? -1 : 1)),
        ),
      );
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  }
  return (
    <div
      className="resize-handle"
      role="separator"
      tabIndex={0}
      aria-label={label}
      aria-orientation="vertical"
      aria-valuenow={value}
      aria-valuemin={min}
      aria-valuemax={max}
      onPointerDown={start}
      onKeyDown={(e) => {
        if (["ArrowLeft", "ArrowRight"].includes(e.key)) {
          e.preventDefault();
          onChange(
            Math.min(
              max,
              Math.max(
                min,
                value +
                  (e.key === "ArrowRight" ? 16 : -16) * (reverse ? -1 : 1),
              ),
            ),
          );
        }
      }}
    />
  );
}

export default function App() {
  const confirmAction = useConfirmation();
  const [dirtyFile, setDirtyFile] = useState(false);
  const [dirtyWorkflow, setDirtyWorkflow] = useState(false);
  const dirtyWorkflowRef = useRef(false),
    workflowDraftRevision = useRef(0);
  const handleWorkflowDirtyChange = useCallback((dirty: boolean) => {
    dirtyWorkflowRef.current = dirty;
    workflowDraftRevision.current++;
    setDirtyWorkflow(dirty);
  }, []);
  const dirtyFileRef = useRef(false),
    fileDraftRevision = useRef(0);
  const handleDirtyChange = useCallback((dirty: boolean) => {
    dirtyFileRef.current = dirty;
    fileDraftRevision.current++;
    setDirtyFile(dirty);
  }, []);
  async function mayLeaveFile() {
    if (!dirtyFileRef.current && !dirtyWorkflowRef.current) return true;
    const snapshot = {
      owner: composer.selection(),
      revision: fileDraftRevision.current,
      workflowRevision: workflowDraftRevision.current,
    };
    return confirmUnchanged(
      snapshot,
      (captured) =>
        composer.isCurrent(captured.owner) &&
        fileDraftRevision.current === captured.revision &&
        workflowDraftRevision.current === captured.workflowRevision,
      () =>
        confirmAction({
          title: dirtyWorkflowRef.current
            ? "Discard unsaved workflow changes?"
            : "Discard unsaved file changes?",
          description: "Leaving this editor will discard its unsaved changes.",
          confirmLabel: "Discard changes",
          cancelLabel: "Keep editing",
          danger: true,
        }),
    );
  }
  const [state, setState] = useState<State>(emptyState),
    [ready, setReady] = useState(false),
    [hydrated, setHydrated] = useState(false),
    [backendError, setBackendError] = useState(""),
    [toast, setToast] = useState<{ message: string; error: boolean } | null>(
      null,
    );
  const reportError = useCallback(
    (message: string) => setToast({ message, error: true }),
    [],
  );
  const [, refreshComposer] = useState(0);
  const [composer] = useState(() =>
    createComposerStore(
      {
        workspaceId: localStorage.getItem("gemma.workspace") || "",
        sessionId: localStorage.getItem("gemma.session") || "",
      },
      () => refreshComposer((revision) => revision + 1),
      {
        get: (owner) => api<StoredDraft>("draft.get", owner),
        save: (input) => api<StoredDraft>("draft.save", input),
      },
    ),
  );
  const { workspaceId, sessionId } = composer.selection();
  const [turnSkill, setTurnSkill] = useState<{
    skill: TurnSkill;
    owner: ReturnType<typeof composer.selection>;
    agentId: string;
  }>();
  const { text: prompt, attachments, focusedRunId } = composer.read();
  const sending = composer.isSending();
  const draftStatus = composer.persistenceStatus();
  useEffect(() => {
    if (workspaceId)
      void composer.load({ workspaceId, sessionId }).catch(() => {});
  }, [composer, workspaceId, sessionId]);
  function selectConversation(nextWorkspace: string, nextSession = "") {
    composer.select({ workspaceId: nextWorkspace, sessionId: nextSession });
  }
  function setPrompt(text: string) {
    composer.update({ text });
  }
  function setAttachments(update: (previous: string[]) => string[]) {
    composer.update({ attachments: update(composer.read().attachments) });
  }
  const [checkCommands, setCheckCommands] = useState<Record<string, string>>(
      {},
    ),
    [checkOpen, setCheckOpen] = useState(false);
  const checkText = useMemo(
    () => checkCommands[workspaceId] ?? storedCheckCommand(workspaceId),
    [checkCommands, workspaceId],
  );
  const check = useMemo(() => parseCheckCommand(checkText), [checkText]);
  // A focused continuation is bound to its source contract, and an invalid
  // command stays visible so the reason sending is blocked is never hidden.
  const checkVisible = !focusedRunId && (checkOpen || !check.ok),
    checkActive = !focusedRunId && check.ok && check.argv.length > 0;
  const checkInputRef = useRef<HTMLInputElement>(null);
  function setCheckText(text: string) {
    // Editing pins the panel open so it never vanishes once an error clears.
    setCheckOpen(true);
    setCheckCommands((current) => ({ ...current, [workspaceId]: text }));
    storeCheckCommand(workspaceId, text);
  }
  const [view, setView] = useState<View>("chat"),
    [tab, setTab] = useState<WorkTab>("chat"),
    [messages, setMessages] = useState<Message[]>([]),
    [sessionEvents, setSessionEvents] = useState<Event[]>([]),
    [sessionError, setSessionError] = useState(""),
    [sessionLoading, setSessionLoading] = useState(false),
    [visibleMessages, setVisibleMessages] = useState(40);
  const [olderLoading, setOlderLoading] = useState(false),
    [historyError, setHistoryError] = useState("");
  const olderRequests = useRef(new Set<string>());
  const historyGenerations = useRef(new Map<string, number>());
  const sessionCache = useRef(new Map<string, SessionHistory>());
  const sessionRequests = useRef(new Map<string, Promise<void>>());
  const entityCursor = useRef<number | undefined>(undefined),
    activityCursor = useRef(0),
    stateCatchingUp = useRef(false);
  const [inspector, setInspector] = useState(() => window.innerWidth > 800),
    [inspectorTab, setInspectorTab] = useState<
      "activity" | "graph" | "context" | "plan" | "runtime"
    >("activity"),
    [sidebarOpen, setSidebarOpen] = useState(true),
    [sidebarWidth, setSidebarWidth] = useState(238),
    [inspectorWidth, setInspectorWidth] = useState(320);
  const [workspaceModal, setWorkspaceModal] = useState(false),
    [workspacePath, setWorkspacePath] = useState(""),
    [workspaceName, setWorkspaceName] = useState(""),
    [workspaceBusy, setWorkspaceBusy] = useState(false),
    [commandOpen, setCommandOpen] = useState(false),
    [commandQuery, setCommandQuery] = useState("");
  const [approvalInbox, setApprovalInbox] = useState(false);
  const [savingArtifact, setSavingArtifact] = useState("");
  const [forkingMessage, setForkingMessage] = useState("");
  const savedArtifactMessages = useMemo(
    () =>
      new Set(
        state.artifacts
          .map((artifact) => artifact.sourceMessageId)
          .filter(Boolean),
      ),
    [state.artifacts],
  );
  const [reviewTarget, setReviewTarget] = useState<{
    input: ReviewInput;
    owner: ComposerSelection;
    draftRevision?: number;
    agentId?: string;
    model: string;
    chatModel?: ChatModelPreference;
  }>();
  const reviewReturnFocus = useRef<HTMLElement | null>(null);
  const [modelPickerOwner, setModelPickerOwner] = useState<ComposerSelection>();
  const modelReturnFocus = useRef<HTMLElement | null>(null);
  const [newChatModels, setNewChatModels] = useState<
    Record<string, ChatModelPreference | undefined>
  >({});
  const [savingModelIds, setSavingModelIds] = useState(new Set<string>());
  const [agentId, setAgentId] = useState(""),
    [attachmentModal, setAttachmentModal] = useState(false),
    [attachmentPath, setAttachmentPath] = useState("");
  const stateRef = useRef(state),
    refreshFailed = useRef(false),
    sessionRef = useRef(sessionId),
    scrollRef = useRef<HTMLDivElement>(null),
    composerRef = useRef<HTMLTextAreaElement>(null),
    sticky = useRef(true);
  stateRef.current = state;
  sessionRef.current = sessionId;
  const workspace = state.workspaces.find((w) => w.id === workspaceId),
    sessions = state.sessions.filter((s) => s.workspaceId === workspaceId),
    session = state.sessions.find((s) => s.id === sessionId);
  const runs = useMemo(
      () => state.runs.filter((r) => r.sessionId === sessionId),
      [state.runs, sessionId],
    ),
    run = currentRun(runs),
    working = !!run && activeStatuses.has(run.status),
    events = useMemo(
      () =>
        mergeEvents(
          sessionEvents,
          state.events.filter((e) => runs.some((r) => r.id === e.runId)),
        ),
      [sessionEvents, state.events, runs],
    ),
    approvals = state.approvals.filter(
      (a) =>
        runs.some((r) => r.id === a.runId) &&
        ["pending", "waiting", ""].includes(a.status || ""),
    );
  const conversationArtifacts = useMemo(
    () =>
      artifactsForConversation(state.artifacts, runs, workspaceId, sessionId),
    [state.artifacts, runs, workspaceId, sessionId],
  );
  const completedRunIds = useMemo(
    () =>
      new Set(
        runs
          .filter((item) => item.status === "completed" && !item.incomplete)
          .map((item) => item.id),
      ),
    [runs],
  );
  const runFiles = useMemo(
    () =>
      run
        ? conversationArtifacts.filter(
            (artifact) => artifact.runId === run.id && artifact.path,
          )
        : [],
    [conversationArtifacts, run],
  );
  const pendingApprovals = state.approvals.filter((a) =>
    ["pending", "waiting", ""].includes(a.status || ""),
  );
  const focusedRun = runs.find((item) => item.id === focusedRunId);
  const canFocusRun =
    !!run &&
    !run.workflowId &&
    ["completed", "failed", "cancelled", "interrupted"].includes(run.status);
  const focusValid =
    !focusedRunId || (canFocusRun && focusedRun?.id === run?.id);
  const effectiveAgentId = focusedRunId
    ? focusedRun?.agentId || "default"
    : agentId || "default";
  const globalApprovalKey = pendingApprovals
    .filter((a) => !a.runId)
    .map((a) => a.id)
    .join("|");
  useEffect(() => {
    if (globalApprovalKey) setApprovalInbox(true);
  }, [globalApprovalKey]);
  const loadSession = useCallback((sid: string): Promise<void> => {
    const existing = sessionRequests.current.get(sid);
    if (existing) return existing;
    const request = (async () => {
      let cache = sessionCache.current.get(sid) || {
        messages: [],
        events: [],
        cursor: 0,
        hasMore: false,
      };
      for (let pageNumber = 0; pageNumber < 3; pageNumber++) {
        const page = await api<SessionPage>("session.get", {
          id: sid,
          after: cache.cursor,
          limit: 1000,
          messageCursor: cache.messageCursor,
        });
        // History paging may finish while this poll is in flight. Preserve
        // that newer cache window when the server omitted unchanged bodies.
        cache = mergeSessionPage(sessionCache.current.get(sid) || cache, page);
        cacheSession(sessionCache.current, sid, cache, sessionRef.current);
        if (sessionRef.current === sid) {
          setMessages(cache.messages);
          setSessionEvents(cache.events);
          setSessionError("");
          setSessionLoading(false);
        }
        if (!cache.hasMore) break;
      }
    })()
      .catch((error) => {
        const cached = sessionCache.current.get(sid);
        if (cached) cached.hasMore = false;
        throw error;
      })
      .finally(() => sessionRequests.current.delete(sid));
    sessionRequests.current.set(sid, request);
    return request;
  }, []);
  async function loadEarlierMessages() {
    const sid = sessionRef.current,
      previous = sessionCache.current.get(sid);
    if (
      !previous?.messagesHaveMore ||
      !previous.messageCursor ||
      olderRequests.current.has(sid)
    )
      return;
    olderRequests.current.add(sid);
    const generation = historyGenerations.current.get(sid) || 0;
    setOlderLoading(true);
    setHistoryError("");
    const container = scrollRef.current;
    const anchor = container?.querySelector<HTMLElement>("[data-message-id]");
    const anchorID = anchor?.dataset.messageId,
      anchorTop = anchor?.getBoundingClientRect().top;
    try {
      const page = await api<OlderMessagesPage>("session.messages", {
        id: sid,
        before: previous.messageBefore,
        revision: previous.messageCursor,
        limit: 100,
      });
      const current = sessionCache.current.get(sid);
      if ((historyGenerations.current.get(sid) || 0) !== generation) return;
      if (
        !current ||
        current.messageCursor !== previous.messageCursor ||
        current.messageBefore !== previous.messageBefore
      )
        throw new Error(
          "Conversation changed while loading history. Refresh the latest messages to retry.",
        );
      const merged = prependMessages(current, page);
      cacheSession(sessionCache.current, sid, merged, sessionRef.current);
      if (sessionRef.current === sid) {
        sticky.current = false;
        setMessages(merged.messages);
        setVisibleMessages(merged.messages.length);
        window.requestAnimationFrame(() => {
          if (sessionRef.current !== sid || anchorTop === undefined) return;
          const next = Array.from(
            scrollRef.current?.querySelectorAll<HTMLElement>(
              "[data-message-id]",
            ) || [],
          ).find((element) => element.dataset.messageId === anchorID);
          if (next && scrollRef.current)
            scrollRef.current.scrollTop +=
              next.getBoundingClientRect().top - anchorTop;
        });
      }
    } catch (error) {
      if (sessionRef.current === sid) setHistoryError((error as Error).message);
    } finally {
      olderRequests.current.delete(sid);
      if (sessionRef.current === sid) setOlderLoading(false);
    }
  }
  async function latestMessages() {
    const sid = sessionRef.current;
    historyGenerations.current.set(
      sid,
      (historyGenerations.current.get(sid) || 0) + 1,
    );
    setHistoryError("");
    try {
      await sessionRequests.current.get(sid);
      const cache = sessionCache.current.get(sid);
      if (cache)
        sessionCache.current.set(sid, { ...cache, messageCursor: undefined });
      await loadSession(sid);
      if (sessionRef.current === sid) {
        setVisibleMessages(40);
        sticky.current = true;
      }
    } catch (error) {
      if (sessionRef.current === sid) setHistoryError((error as Error).message);
    }
  }
  const refreshTask = useCallback(async () => {
    try {
      let normalized = stateRef.current;
      async function fullSnapshot() {
        const snapshot = normalizeState(await api<Partial<State>>("state"));
        entityCursor.current = snapshot.entityCursor;
        activityCursor.current = Math.max(
          0,
          ...snapshot.events.map((event) => event.seq),
        );
        stateCatchingUp.current = false;
        return snapshot;
      }
      if (entityCursor.current === undefined) normalized = await fullSnapshot();
      else {
        for (let pageNumber = 0; pageNumber < 3; pageNumber++) {
          const page = await api<StateRefreshPage>("state.refresh", {
            after: entityCursor.current,
            eventAfter: activityCursor.current,
            liveCursor: normalized.liveCursor,
            limit: 200,
          });
          const merged = applyStateRefresh(
            normalized,
            page,
            entityCursor.current!,
            activityCursor.current,
          );
          if (!merged) {
            normalized = await fullSnapshot();
            break;
          }
          normalized = merged.state;
          entityCursor.current = merged.cursor;
          activityCursor.current = merged.eventCursor;
          stateCatchingUp.current = merged.hasMore;
          if (!merged.hasMore) break;
        }
      }
      setState(normalized);
      const presentSessions = new Set(
        normalized.sessions.map((session) => session.id),
      );
      for (const id of sessionCache.current.keys()) {
        if (!presentSessions.has(id)) sessionCache.current.delete(id);
      }
      stateRef.current = normalized;
      setBackendError("");
      refreshFailed.current = false;
      setReady(true);
      setHydrated(true);
      const sid = sessionRef.current;
      if (sid && normalized.sessions.some((s) => s.id === sid)) {
        await loadSession(sid).catch((e) => {
          if (sessionRef.current === sid) {
            setSessionError((e as Error).message);
            setSessionLoading(false);
          }
        });
      }
    } catch (e) {
      // A later page may fail after earlier local merges. Resume from a full
      // snapshot so no partially applied page advances the visible cursor.
      entityCursor.current = undefined;
      stateCatchingUp.current = false;
      refreshFailed.current = true;
      setBackendError((e as Error).message);
      setReady(true);
    }
  }, [loadSession]);
  const refresh = useMemo(
    () => createRefreshCoordinator(refreshTask),
    [refreshTask],
  );
  useEffect(() => {
    let disposed = false,
      running = false,
      rerun = false,
      failures = 0,
      timer: ReturnType<typeof setTimeout>;
    async function tick() {
      if (disposed) return;
      if (running) {
        rerun = true;
        return;
      }
      running = true;
      await refresh();
      running = false;
      failures = refreshFailed.current ? failures + 1 : 0;
      if (!disposed) {
        if (rerun && !document.hidden) {
          rerun = false;
          void tick();
          return;
        }
        rerun = false;
        const s = stateRef.current;
        const busy =
          s.runs.some((r) => activeStatuses.has(r.status)) ||
          s.runtime.pulls?.some((p) => !pullJobFinished(p)) ||
          s.experiments.some((e) => activeStatuses.has(e.status));
        const managedBusy =
          s.managedRuntime?.jobs.some(
            (job) => !managedJobFinished(job.status),
          ) ||
          ["starting", "checking", "stopping"].includes(
            s.managedRuntime?.process.status || "",
          );
        const catchingUp =
          stateCatchingUp.current ||
          sessionCache.current.get(sessionRef.current)?.hasMore;
        clearTimeout(timer);
        timer = setTimeout(
          tick,
          refreshDelay({
            hidden: document.hidden,
            failures,
            catchingUp: !!catchingUp,
            busy: !!busy || !!managedBusy,
          }),
        );
      }
    }
    function visibilityChanged() {
      clearTimeout(timer);
      if (document.hidden) timer = setTimeout(tick, 30000);
      else void tick();
    }
    document.addEventListener("visibilitychange", visibilityChanged);
    void tick();
    return () => {
      disposed = true;
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", visibilityChanged);
    };
  }, [refresh]);
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const unsubscribe = subscribeLiveEvents(() => {
      if (document.hidden || timer !== undefined) return;
      timer = setTimeout(() => {
        timer = undefined;
        if (!document.hidden) void refresh();
      }, 40);
    });
    return () => {
      if (timer !== undefined) clearTimeout(timer);
      unsubscribe();
    };
  }, [refresh]);
  useEffect(() => {
    document.documentElement.dataset.theme = state.settings.theme;
    document.documentElement.style.colorScheme =
      state.settings.theme === "light" ? "light" : "dark";
  }, [state.settings.theme]);
  useEffect(() => {
    if (toast) {
      const t = setTimeout(() => setToast(null), 6500);
      return () => clearTimeout(t);
    }
  }, [toast]);
  useEffect(() => {
    const preventUnload = (event: BeforeUnloadEvent) => {
      if (!dirtyFile && !dirtyWorkflow && !composer.hasUnsaved()) return;
      event.preventDefault();
      event.returnValue = "";
    };
    window.addEventListener("beforeunload", preventUnload);
    return () => window.removeEventListener("beforeunload", preventUnload);
  }, [dirtyFile, dirtyWorkflow, composer]);
  useEffect(() => {
    if (!hydrated || sending || forkingMessage || backendError) return;
    const restored = restoreSelection(
      state.workspaces,
      state.sessions,
      workspaceId,
      sessionId,
    );
    selectConversation(restored.workspaceId, restored.sessionId);
  }, [
    state.workspaces,
    state.sessions,
    hydrated,
    workspaceId,
    sessionId,
    sending,
    forkingMessage,
    backendError,
  ]);
  useEffect(() => {
    localStorage.setItem("gemma.workspace", workspaceId);
  }, [workspaceId]);
  useEffect(() => {
    localStorage.setItem("gemma.session", sessionId);
    historyGenerations.current.set(
      sessionId,
      (historyGenerations.current.get(sessionId) || 0) + 1,
    );
    setAttachmentModal(false);
    setAttachmentPath("");
    const cached = sessionCache.current.get(sessionId);
    setMessages(cached?.messages || []);
    setSessionEvents(cached?.events || []);
    setSessionError("");
    setSessionLoading(!!sessionId && !cached);
    setVisibleMessages(40);
    setHistoryError("");
    setOlderLoading(olderRequests.current.has(sessionId));
    if (sessionId)
      void loadSession(sessionId).catch((e) => {
        if (sessionRef.current === sessionId) {
          setSessionError((e as Error).message);
          setSessionLoading(false);
        }
      });
    sticky.current = true;
  }, [sessionId, loadSession]);
  useEffect(() => {
    if (sticky.current && scrollRef.current)
      scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
  }, [messages, events, approvals, conversationArtifacts]);
  useEffect(() => {
    const handle = (e: KeyboardEvent) => {
      if (modelPickerOwner && composer.isCurrent(modelPickerOwner)) return;
      if ((e.metaKey || e.ctrlKey) && e.key === "k") {
        e.preventDefault();
        setCommandOpen((o) => !o);
      }
      if ((e.metaKey || e.ctrlKey) && e.key === "b") {
        e.preventDefault();
        setSidebarOpen((o) => !o);
      }
      if (
        (e.metaKey || e.ctrlKey) &&
        e.shiftKey &&
        e.key.toLowerCase() === "n"
      ) {
        e.preventDefault();
        void newSession();
      }
      if (e.key === "Escape" && working && !commandOpen) {
        composerRef.current?.blur();
      }
    };
    window.addEventListener("keydown", handle);
    return () => window.removeEventListener("keydown", handle);
  }, [workspaceId, working, commandOpen, dirtyFile, composer, modelPickerOwner]);
  const action: Action = async <T,>(method: string, params: unknown = {}) => {
    try {
      const result = await api<T>(method, params);
      await refresh(true);
      return result === undefined ? ({} as T) : result;
    } catch (e) {
      setToast({ message: (e as Error).message, error: true });
      return undefined;
    }
  };
  async function saveResponseArtifact(message: Message) {
    if (savingArtifact) return;
    const owner = composer.selection();
    setSavingArtifact(message.id);
    try {
      const saved = await action<Artifact>("artifact.saveMessage", {
        sessionId: message.sessionId,
        messageId: message.id,
      });
      if (saved && composer.isCurrent(owner)) {
        setToast({ message: "Saved to conversation artifacts", error: false });
        sticky.current = true;
        requestAnimationFrame(() => {
          if (scrollRef.current && composer.isCurrent(owner))
            scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
        });
      }
    } finally {
      setSavingArtifact("");
    }
  }
  async function forkConversation(message: Message) {
    if (forkingMessage) return;
    const owner = composer.selection();
    setForkingMessage(message.id);
    try {
      const branch = await api<Session>("session.fork", {
        sessionId: message.sessionId,
        messageId: message.id,
      });
      if (!branch?.id || branch.workspaceId !== owner.workspaceId)
        throw new Error(
          "The service returned a branch for a different workspace.",
        );
      setState((current) =>
        current.sessions.some((s) => s.id === branch.id)
          ? current
          : { ...current, sessions: [...current.sessions, branch] },
      );
      if (composer.isCurrent(owner)) {
        sticky.current = true;
        selectConversation(owner.workspaceId, branch.id);
        setToast({ message: "Conversation branch created", error: false });
      }
      await refresh(true);
    } catch (error) {
      reportError((error as Error).message);
    } finally {
      setForkingMessage("");
    }
  }
  async function newSession() {
    if (!(await mayLeaveFile())) return;
    if (!workspaceId) {
      setWorkspaceModal(true);
      return;
    }
    selectConversation(workspaceId);
    setView("chat");
    setTab("chat");
    setTimeout(() => composerRef.current?.focus(), 0);
  }
  async function addWorkspace(pick = false) {
    if (!(await mayLeaveFile())) return;
    const owner = composer.selection();
    setWorkspaceBusy(true);
    try {
      const r = await action<{ id: string; path?: string }>(
        "workspace." + (pick ? "pick" : "add"),
        pick ? {} : { path: workspacePath, name: workspaceName },
      );
      if (r?.id) {
        if (composer.isCurrent(owner)) selectConversation(r.id);
        setWorkspaceModal(false);
        setWorkspacePath("");
        setWorkspaceName("");
        setView("chat");
      }
    } finally {
      setWorkspaceBusy(false);
    }
  }
  async function send() {
    if (reviewCommand) {
      if (canReview && draftStatus.loaded && !draftStatus.conflict)
        launchReview(
          { text: reviewCommand[1] ?? "" },
          composer.read().revision,
        );
      return;
    }
    if (!canSend) return;
    if (
      !prompt.trim() ||
      sending ||
      working ||
      !workspaceId ||
      sessionLoading ||
      sessionError
    )
      return;
    const submission = composer.begin({
      agentId: effectiveAgentId,
      model: selectedProfile.effective ? selectedModel : explicitModel,
      skillId: selectedTurnSkill?.id,
      ...(check.ok && check.argv.length && !focusedRunId
        ? { verificationContract: checkContract(check.argv) }
        : {}),
    });
    if (!submission) return;
    try {
      await submitDraft(composer, submission, {
        createSession: (params) =>
          api<Session>("session.create", {
            ...params,
            ...(newChatModel ? { chatModel: newChatModel } : {}),
          }),
        startRun: (params) =>
          submission.focusedRunId
            ? api("context.focus", {
                ...params,
                runId: submission.focusedRunId,
              })
            : api("run.start", params),
      });
      if (!submission.sessionId)
        clearNewChatModel(submission.workspaceId, newChatModel);
      if (submission.skillId)
        setTurnSkill((current) =>
          current === turnSkill ? undefined : current,
        );
      if (
        composer.selection().workspaceId === submission.workspaceId &&
        composer.selection().sessionId === submission.sessionId
      )
        sticky.current = true;
    } catch (error) {
      reportError((error as Error).message);
    } finally {
      try {
        await refresh(true);
      } finally {
        composer.finish(submission);
      }
    }
  }
  async function chooseFocusedContinuation(source: Run) {
    const owner = composer.selection();
    if (!(await mayLeaveFile()) || !composer.isCurrent(owner)) return;
    const latest = currentRun(
      stateRef.current.runs.filter(
        (item) => item.sessionId === owner.sessionId,
      ),
    );
    if (
      latest?.id !== source.id ||
      source.workspaceId !== owner.workspaceId ||
      source.workflowId ||
      !["completed", "failed", "cancelled", "interrupted"].includes(
        latest.status,
      )
    ) {
      reportError(
        "Choose the latest stopped ordinary run for a focused continuation.",
      );
      return;
    }
    composer.update({ focusedRunId: source.id });
    setView("chat");
    setTab("chat");
    requestAnimationFrame(() => composerRef.current?.focus());
  }

  const streamed = useMemo(
    () => streamedOutput(run, messages, events),
    [run, messages, events],
  );
  const hasStreamMessage =
    run && messages.some((m) => m.role === "assistant" && m.runId === run.id);
  const selectedAgent = state.agents.find((a) => a.id === effectiveAgentId);
  const selectedTurnSkill =
    turnSkill &&
    !focusedRunId &&
    turnSkill.agentId === effectiveAgentId &&
    composer.isCurrent(turnSkill.owner)
      ? turnSkill.skill
      : undefined;
  const selectedProfile = completionProfile(
    state,
    workspaceId,
    effectiveAgentId,
  );
  const selectedRuntime = selectedProfile.runtimeId;
  const newChatModel = newChatModels[workspaceId];
  const chatModel = sessionId ? session?.chatModel : newChatModel;
  const explicitModel =
    !selectedProfile.effective && chatModel?.runtimeId === selectedRuntime
      ? chatModel.model
      : undefined;
  const selectedModel = explicitModel || selectedProfile.model;
  const selectedModels = completionModels(state, selectedRuntime);
  const selectedModelRecord = selectedModels.find(
    (m) => m.name === selectedModel,
  );
  const completionSelected = isCompletionModel(
    selectedModelRecord || { name: selectedModel },
  );
  const readiness = selectedProfile.effective?.error
    ? {
        ready: false,
        reason: `Workspace profile needs attention: ${selectedProfile.effective.error}`,
        action: "profile" as const,
      }
    : completionReadiness(
        state,
        selectedModel,
        selectedRuntime,
        selectedProfile.contextSize,
      );
  const modelSaving = savingModelIds.has(sessionId);
  const modelPickerOpen =
    !!modelPickerOwner && composer.isCurrent(modelPickerOwner);
  const modelLock = selectedProfile.effective
    ? readiness.action === "profile"
      ? readiness.reason
      : "The workspace's qualified profile fixes the model. Manage the profile in Harness Lab."
    : working || sending
      ? "Wait for the current run to stop before switching models."
      : undefined;
  const useChatModelPicker = view === "chat" && tab === "chat" && !!workspace;

  function openModelPicker(trigger: HTMLElement) {
    modelReturnFocus.current = trigger;
    setModelPickerOwner(composer.selection());
  }

  function clearNewChatModel(
    workspace: string,
    choice: ChatModelPreference | undefined,
  ) {
    if (!choice) return;
    setNewChatModels((current) => {
      if (current[workspace] !== choice) return current;
      const next = { ...current };
      delete next[workspace];
      return next;
    });
  }

  async function selectChatModel(name: string) {
    if (!modelPickerOpen || modelLock || modelSaving) return;
    if (
      name &&
      !completionReadiness(
        state,
        name,
        selectedRuntime,
        selectedProfile.contextSize,
      ).ready
    )
      return;
    if (name === explicitModel || (!name && !chatModel)) return;
    const choice = name ? { model: name, runtimeId: selectedRuntime } : null;
    if (!sessionId) {
      if (choice)
        setNewChatModels((current) => ({ ...current, [workspaceId]: choice }));
      else clearNewChatModel(workspaceId, newChatModel);
      return;
    }
    setSavingModelIds((current) => new Set(current).add(sessionId));
    try {
      await api<Session>("session.model.save", {
        workspaceId,
        sessionId,
        chatModel: choice,
      });
      await refresh(true);
    } catch (error) {
      reportError(
        `Could not save the conversation model: ${(error as Error).message}`,
      );
    } finally {
      setSavingModelIds((current) => {
        const next = new Set(current);
        next.delete(sessionId);
        return next;
      });
    }
  }

  const pickerModels = modelPickerOpen
    ? [
        ...selectedModels.filter(isCompletionModel).map((item) => ({
          name: item.name,
          detail: [
            item.parameterSize,
            item.quantization,
            item.loaded ? "Loaded" : undefined,
          ]
            .filter(Boolean)
            .join(" · "),
          unavailableReason:
            completionReadiness(
              state,
              item.name,
              selectedRuntime,
              selectedProfile.contextSize,
            ).reason || undefined,
        })),
        ...(explicitModel &&
        !selectedModels.some(
          (item) => item.name === explicitModel && isCompletionModel(item),
        )
          ? [{ name: explicitModel, unavailableReason: readiness.reason }]
          : []),
      ]
    : [];
  const runtimeLabel =
    selectedRuntime === "ollama-default"
      ? "Ollama"
      : state.managedRuntime?.catalog.find(
            (item) => item.id === selectedRuntime,
          )?.provider === "omlx"
        ? "oMLX"
        : "MLX";
  const reviewCommand = /^\/egm-review(?:\s+([\s\S]*))?$/.exec(
    prompt.trimStart(),
  );
  const canReview =
    !!workspace &&
    readiness.ready &&
    completionSelected &&
    !modelSaving &&
    !working &&
    !sending &&
    !sessionLoading &&
    !sessionError;
  const canSend = reviewCommand
    ? canReview && draftStatus.loaded && !draftStatus.conflict
    : !!workspace &&
      readiness.ready &&
      draftStatus.loaded &&
      !modelSaving &&
      !draftStatus.conflict &&
      focusValid &&
      (!!focusedRunId || check.ok) &&
      !!prompt.trim() &&
      !working &&
      !sessionLoading &&
      !sessionError &&
      !sending &&
      completionSelected;
  function launchReview(input: ReviewInput, draftRevision?: number) {
    if (!canReview) return;
    const focused = document.activeElement;
    reviewReturnFocus.current =
      focused instanceof HTMLElement &&
      focused !== document.body &&
      !focused.closest("[role=dialog]")
        ? focused
        : composerRef.current;
    setReviewTarget({
      input,
      owner: composer.selection(),
      draftRevision,
      agentId: effectiveAgentId || undefined,
      model: selectedModel,
      chatModel,
    });
  }
  function openArtifactReview(artifact: Artifact) {
    launchReview({ artifactId: artifact.id, name: artifact.name });
  }
  async function navigate(v: View) {
    if (v !== view && !(await mayLeaveFile())) return;
    setView(v);
    setModelPickerOwner(undefined);
    setCommandOpen(false);
    setCommandQuery("");
  }
  const pageProps = { state, action, workspaceId, sessionId };
  const inspectedModelName = run?.model || selectedModel;
  const inspectedRuntime = run
    ? run.runtimeBinding?.runtimeId || "ollama-default"
    : selectedRuntime;
  const inspectedNative = inspectedRuntime !== "ollama-default";
  const inspectedModel = completionModels(state, inspectedRuntime).find(
    (m) => m.name === inspectedModelName,
  );
  const nativeProcess = state.managedRuntime?.process;
  const nativeLoaded =
    nativeProcess?.status === "running" &&
    nativeProcess.buildId === inspectedRuntime &&
    state.managedRuntime?.modelCatalog.some(
      (item) =>
        item.id === nativeProcess.modelId &&
        item.serveName === inspectedModelName,
    );
  const loadedModel = inspectedNative
    ? undefined
    : state.runtime.models?.find(
        (m) => m.name === inspectedModelName || m.model === inspectedModelName,
      );
  const loadedContext = inspectedNative
    ? nativeLoaded
      ? nativeProcess?.contextTokens
      : undefined
    : (loadedModel?.context_length ?? inspectedModel?.loadedContextLength);
  const inspectedRuntimeError = inspectedNative
    ? nativeProcess?.error
    : state.runtime.error;
  const measuredPerformance = runMetrics(run);
  const memoryGuidance = modelMemoryGuidance(
    inspectedModel?.size,
    state.runtime.memoryBytes,
  );
  const readOnly =
    state.settings.mode === "read-only" || selectedAgent?.mode === "read-only";
  const workspaceRuns = new Set(
    state.runs.filter((r) => r.workspaceId === workspaceId).map((r) => r.id),
  );
  const fileRevision =
    state.events
      .filter(
        (e) =>
          workspaceRuns.has(e.runId) &&
          (e.type === "run_completed" ||
            (e.type === "tool_completed" &&
              ["write_file", "edit_file"].includes(e.tool || e.title))),
      )
      .at(-1)?.seq || 0;
  const saveDisabledReason =
    state.settings.mode === "read-only"
      ? "Workspace settings are read only."
      : state.runs.some(
            (r) =>
              r.workspaceId === workspaceId && activeStatuses.has(r.status),
          )
        ? "Wait for the active workspace run before saving changes."
        : "";
  return (
    <div
      className="desktop-shell"
      style={
        {
          "--sidebar-width": `${sidebarWidth}px`,
          "--inspector-width": `${inspectorWidth}px`,
        } as CSSProperties
      }
    >
      {sidebarOpen && (
        <aside className="sidebar">
          <div className="brand" onClick={() => navigate("chat")}>
            <Orb />
            <span>
              Gemma<span>Desktop</span>
            </span>
          </div>
          <button
            className="search-button"
            onClick={() => setCommandOpen(true)}
          >
            <Search size={15} />
            <span>Find anything</span>
            <kbd>⌘ K</kbd>
          </button>
          <div className="sidebar-section-label">
            <span>WORKSPACES</span>
            <Button
              size="icon"
              variant="ghost"
              onClick={() => setWorkspaceModal(true)}
              aria-label="Add workspace"
            >
              <Plus size={15} />
            </Button>
          </div>
          <div className="workspace-list">
            {state.workspaces.map((w) => (
              <div
                key={w.id}
                className={`workspace-item ${w.id === workspaceId ? "selected" : ""}`}
              >
                <button
                  onClick={async () => {
                    if (!(await mayLeaveFile())) return;
                    if (w.id !== workspaceId) selectConversation(w.id);
                    setView("chat");
                    setTab("chat");
                  }}
                >
                  <FolderOpen size={18} />
                  <span>
                    <strong>{w.name}</strong>
                    <small title={w.path}>
                      {w.path.replace(/^\/Users\/[^/]+/, "~")}
                    </small>
                  </span>
                </button>
                <Button
                  size="icon"
                  variant="ghost"
                  className="workspace-remove"
                  aria-label={`Remove workspace ${w.name}`}
                  onClick={async () => {
                    if (w.id === workspaceId && !(await mayLeaveFile())) return;
                    if (
                      await confirmAction({
                        title: "Remove workspace?",
                        description: `Remove “${w.name}” from Gemma Desktop? Files on disk will remain.`,
                        confirmLabel: "Remove workspace",
                        danger: true,
                      })
                    )
                      await action("workspace.remove", { id: w.id });
                  }}
                >
                  <X size={12} />
                </Button>
              </div>
            ))}
            {!state.workspaces.length && (
              <button
                className="add-workspace-empty"
                onClick={() => setWorkspaceModal(true)}
              >
                <Plus size={16} />
                Add a workspace
              </button>
            )}
          </div>
          <div className="nav-divider" />
          <nav className="primary-nav" aria-label="Main navigation">
            {navigation.map(([v, label, Icon]) => (
              <button
                key={v}
                className={view === v ? "selected" : ""}
                onClick={() => navigate(v)}
              >
                <Icon size={18} />
                <span>{label}</span>
                {v === "chat" && sessions.length > 0 && (
                  <small>{sessions.length}</small>
                )}
              </button>
            ))}
          </nav>
          {view === "chat" && sessions.length > 0 && (
            <div className="recent-chats">
              <div className="sidebar-section-label">
                <span>RECENT CHATS</span>
                <Button
                  variant="ghost"
                  size="icon"
                  onClick={newSession}
                  aria-label="New chat"
                >
                  <Plus size={14} />
                </Button>
              </div>
              {sessions
                .slice()
                .reverse()
                .slice(0, 6)
                .map((s) => (
                  <button
                    key={s.id}
                    className={sessionId === s.id ? "selected" : ""}
                    onClick={async () => {
                      if (!(await mayLeaveFile())) return;
                      selectConversation(s.workspaceId, s.id);
                      setTab("chat");
                    }}
                  >
                    <MessageSquare size={13} />
                    <span>{s.title || "New chat"}</span>
                  </button>
                ))}
            </div>
          )}
          <div className="sidebar-bottom">
            <button
              className={view === "lab" ? "selected" : ""}
              onClick={() => navigate("lab")}
            >
              <FlaskConical size={17} />
              <span>Harness Lab</span>
              <span className="mini-label">LAB</span>
            </button>
            <button
              className={view === "settings" ? "selected" : ""}
              onClick={() => navigate("settings")}
            >
              <Settings2 size={17} />
              <span>Settings</span>
            </button>
            <div className="local-note">
              <ShieldCheck size={12} />
              <span>Your space. Your machine.</span>
            </div>
          </div>
        </aside>
      )}
      {sidebarOpen && (
        <ResizeHandle
          value={sidebarWidth}
          onChange={setSidebarWidth}
          min={190}
          max={320}
          label="Sidebar width"
        />
      )}
      <div className="main-shell">
        <header className="titlebar">
          <div className="titlebar-left">
            <Button
              size="icon"
              variant="ghost"
              aria-label="Toggle sidebar"
              onClick={() => setSidebarOpen((v) => !v)}
            >
              <PanelLeft size={17} />
            </Button>
            <span className="titlebar-path">
              {workspace ? (
                <>
                  <FolderOpen size={14} />
                  {workspace.name}
                  <ChevronRight size={12} />
                  <span>
                    {view === "chat"
                      ? tab === "video"
                        ? "Video"
                        : session?.title || "New conversation"
                      : navigation.find((n) => n[0] === view)?.[1] ||
                        { settings: "Settings", lab: "Harness Lab" }[
                          view as "settings" | "lab"
                        ]}
                  </span>
                </>
              ) : (
                "Gemma Desktop"
              )}
            </span>
          </div>
          <div className="titlebar-right">
            <button
              className="model-top"
              aria-haspopup={useChatModelPicker ? "dialog" : undefined}
              aria-expanded={useChatModelPicker ? modelPickerOpen : undefined}
              aria-label={
                useChatModelPicker
                  ? `Chat model: ${selectedModel || "Choose a model"}`
                  : "Manage models"
              }
              disabled={useChatModelPicker && modelSaving}
              onClick={(event) =>
                useChatModelPicker
                  ? openModelPicker(event.currentTarget)
                  : navigate("models")
              }
            >
              <Cpu size={14} />
              <span>
                {(useChatModelPicker
                  ? selectedModel
                  : state.settings.defaultModel) || "Choose a model"}
              </span>
              <ChevronDown size={12} />
            </button>
            {view === "chat" && tab !== "video" && (
              <>
                <span className="titlebar-divider" />
                <Button
                  size="icon"
                  variant="ghost"
                  aria-label="Toggle inspector"
                  aria-pressed={inspector}
                  onClick={() => setInspector((v) => !v)}
                >
                  <PanelRight size={17} />
                </Button>
                <Button
                  size="icon"
                  variant="ghost"
                  aria-label="New conversation"
                  onClick={newSession}
                >
                  <Plus size={17} />
                </Button>
              </>
            )}
          </div>
        </header>
        {backendError && (
          <div className="backend-error" role="alert">
            <AlertTriangle size={15} />
            <span>{backendError}</span>
            <Button
              size="small"
              variant="ghost"
              onClick={() => void refresh(true)}
            >
              <RefreshCw size={13} />
              Retry
            </Button>
          </div>
        )}
        {pendingApprovals.length > 0 && (
          <div className="approval-banner" role="status" aria-live="polite">
            <ShieldCheck size={15} />
            <span>
              {pendingApprovals.length === 1
                ? "One action needs your approval"
                : `${pendingApprovals.length} actions need your approval`}
            </span>
            <Button size="small" onClick={() => setApprovalInbox(true)}>
              Review actions
              <ChevronRight size={12} />
            </Button>
          </div>
        )}
        {!ready ? (
          <div className="app-loading">
            <Orb large />
            <p>Opening your workspace…</p>
          </div>
        ) : view !== "chat" ? (
          <Suspense
            fallback={
              <div className="loading-pane">
                <LoaderCircle className="spin" />
                Opening workspace
              </div>
            }
          >
            {view === "agents" ? (
              <AgentsPage {...pageProps} />
            ) : view === "models" ? (
              <ModelsPage {...pageProps} />
            ) : view === "tools" ? (
              <ToolsPage {...pageProps} />
            ) : view === "skills" ? (
              <SkillsPage {...pageProps} />
            ) : view === "artifacts" ? (
              <ArtifactsPage {...pageProps} />
            ) : view === "settings" ? (
              <SettingsPage {...pageProps} />
            ) : view === "lab" ? (
              <LabPage {...pageProps} />
            ) : (
              <Workflows
                {...pageProps}
                onDirtyChange={handleWorkflowDirtyChange}
              />
            )}
          </Suspense>
        ) : (
          <div className="workbench">
            <main className="work-main">
              <TabList
                className="work-tabs"
                label="Workspace views"
                value={tab}
                panelId="workspace-panel"
                onChange={async (id) => {
                  if (id === tab || (await mayLeaveFile())) setTab(id);
                }}
                items={(
                  [
                    ["chat", "Chat", MessageSquare],
                    ["files", "Files", FileCode2],
                    ["changes", "Changes", GitCompareArrows],
                    ["terminal", "Terminal", TerminalSquare],
                    ["video", "Video", Film],
                    ["memory", "Memory", Brain],
                  ] as const
                ).map(([id, label, Icon]) => ({
                  id,
                  label: (
                    <>
                      <Icon size={14} />
                      {label}
                    </>
                  ),
                  disabled: id !== "chat" && !workspace,
                }))}
              >
                <div className="spacer" />
                {sessionId && tab !== "video" && (
                  <Button
                    size="icon"
                    variant="ghost"
                    aria-label="Delete conversation"
                    onClick={async () => {
                      if (
                        await confirmAction({
                          title: "Delete conversation?",
                          description:
                            "Delete this conversation and its saved history?",
                          confirmLabel: "Delete conversation",
                          danger: true,
                        })
                      ) {
                        const r = await action("session.delete", {
                          id: sessionId,
                        });
                        if (r !== undefined)
                          composer.remove({ workspaceId, sessionId });
                      }
                    }}
                  >
                    <Trash2 size={14} />
                  </Button>
                )}
              </TabList>
              <section
                id="workspace-panel"
                role="tabpanel"
                aria-label={tab}
                className="workspace-panel"
              >
                {tab !== "chat" && workspace ? (
                  <Suspense
                    fallback={
                      <div className="loading-pane">
                        <LoaderCircle className="spin" />
                        Opening {tab}
                      </div>
                    }
                  >
                    {tab === "memory" ? (
                      <MemoryPane key={workspaceId} workspaceId={workspaceId} />
                    ) : tab === "video" ? (
                      <VideoPane
                        key={workspaceId}
                        workspaceId={workspaceId}
                        models={state.models}
                        runtime={state.runtime}
                        defaultModel={state.settings.defaultModel}
                      />
                    ) : tab === "terminal" ? (
                      <TerminalPane
                        key={workspaceId}
                        workspaceId={workspaceId}
                      />
                    ) : (
                      <FilePane
                        key={`${workspaceId}-${tab}`}
                        workspaceId={workspaceId}
                        theme={state.settings.theme}
                        diff={tab === "changes"}
                        onDirtyChange={handleDirtyChange}
                        revision={fileRevision}
                        saveDisabledReason={saveDisabledReason}
                      />
                    )}
                  </Suspense>
                ) : (
                  <>
                    {sessionError && (
                      <div className="backend-error" role="alert">
                        <AlertTriangle size={15} />
                        <span>
                          Could not refresh this conversation: {sessionError}.
                          Previously loaded messages are preserved.
                        </span>
                        <Button size="small" onClick={() => void refresh(true)}>
                          Retry
                        </Button>
                      </div>
                    )}
                    <div
                      className="chat-scroll"
                      ref={scrollRef}
                      onScroll={() => {
                        const el = scrollRef.current;
                        if (el)
                          sticky.current =
                            el.scrollHeight - el.scrollTop - el.clientHeight <
                            100;
                      }}
                    >
                      {sessionLoading && !messages.length ? (
                        <div className="loading-pane">
                          <LoaderCircle className="spin" />
                          Opening conversation…
                        </div>
                      ) : !messages.length &&
                        !streamed &&
                        !working &&
                        !conversationArtifacts.length ? (
                        <div className="welcome">
                          <div className="welcome-art">
                            <div className="orbit-ring ring-one" />
                            <div className="orbit-ring ring-two" />
                            <div className="orbit-ring ring-three" />
                            <Orb large />
                          </div>
                          <h1>
                            Work with <span>Gemma</span>
                          </h1>
                          <p>
                            Ask questions, make changes, or review a plan with a
                            local model.
                          </p>
                          {!workspace ? (
                            <Button
                              variant="default"
                              onClick={() => setWorkspaceModal(true)}
                            >
                              <FolderOpen size={16} />
                              Choose a workspace
                              <ArrowUpRight size={15} />
                            </Button>
                          ) : !readiness.ready ? (
                            <Button
                              variant="default"
                              onClick={() => navigate("models")}
                            >
                              <Cpu size={16} />
                              Set up your model
                              <ArrowUpRight size={15} />
                            </Button>
                          ) : (
                            <div className="suggestions">
                              {[
                                {
                                  icon: FileCode2,
                                  title: "Understand this project",
                                  text: "Explore this workspace and explain its structure, key components, and how to run it.",
                                },
                                {
                                  icon: GitCompareArrows,
                                  title: "Review a plan or diff",
                                  text: "",
                                },
                                {
                                  icon: BookOpen,
                                  title: "Create a useful guide",
                                  text: "Read this workspace and write a concise getting-started guide based on the actual files.",
                                },
                              ].map(({ icon: Icon, title, text }) => (
                                <button
                                  key={title}
                                  onClick={() => {
                                    if (text) {
                                      setPrompt(text);
                                      composerRef.current?.focus();
                                    } else launchReview({ text: "" });
                                  }}
                                >
                                  <Icon size={18} />
                                  <span>{title}</span>
                                  <ArrowUpRight size={13} />
                                </button>
                              ))}
                            </div>
                          )}
                        </div>
                      ) : (
                        <div className="conversation">
                          <div className="conversation-intro">
                            <span>{session?.title || "Conversation"}</span>
                            <small>
                              {session?.parentSessionId
                                ? "Branched conversation"
                                : workspace?.name}
                            </small>
                            {session?.parentRunId && (
                              <WorkspaceRestore
                                key={session.id}
                                sessionId={session.id}
                                busy={working}
                              />
                            )}
                          </div>
                          {sessionCache.current.get(sessionId)?.hasMore && (
                            <p className="muted small">
                              Loading remaining execution history…
                            </p>
                          )}
                          {historyError && (
                            <div className="notice error" role="alert">
                              <span>{historyError}</span>
                              <Button
                                size="small"
                                onClick={() => void latestMessages()}
                              >
                                Refresh latest messages
                              </Button>
                            </div>
                          )}
                          {sessionCache.current.get(sessionId)
                            ?.newerMessages && (
                            <Button
                              size="small"
                              onClick={() => void latestMessages()}
                            >
                              Back to latest messages
                            </Button>
                          )}
                          {messages.length <= visibleMessages &&
                            sessionCache.current.get(sessionId)
                              ?.messagesHaveMore && (
                              <Button
                                className="load-earlier"
                                size="small"
                                loading={olderLoading}
                                onClick={() => void loadEarlierMessages()}
                              >
                                Load earlier messages
                              </Button>
                            )}
                          {messages.length > visibleMessages && (
                            <Button
                              size="small"
                              variant="ghost"
                              onClick={() => {
                                const previousHeight =
                                  scrollRef.current?.scrollHeight || 0;
                                sticky.current = false;
                                setVisibleMessages((count) => count + 40);
                                requestAnimationFrame(() => {
                                  if (scrollRef.current)
                                    scrollRef.current.scrollTop +=
                                      scrollRef.current.scrollHeight -
                                      previousHeight;
                                });
                              }}
                            >
                              Show earlier messages (
                              {messages.length - visibleMessages})
                            </Button>
                          )}
                          {messages.slice(-visibleMessages).map((m) => (
                            <article
                              key={m.id}
                              data-message-id={m.id}
                              className={`message message-${m.role}`}
                            >
                              <div className="message-avatar">
                                {m.role === "user" ? <span>You</span> : <Orb />}
                              </div>
                              <div className="message-body">
                                <div className="message-meta">
                                  <strong>
                                    {m.role === "user"
                                      ? "You"
                                      : m.role === "assistant"
                                        ? "Gemma"
                                        : m.role}
                                  </strong>
                                  <time>
                                    {new Date(m.createdAt).toLocaleTimeString(
                                      [],
                                      { hour: "numeric", minute: "2-digit" },
                                    )}
                                  </time>
                                  {m.role === "assistant" && (
                                    <RunModelLabel
                                      run={runs.find((r) => r.id === m.runId)}
                                    />
                                  )}
                                  {m.role === "assistant" &&
                                    !m.incomplete &&
                                    (!m.runId ||
                                      completedRunIds.has(m.runId)) &&
                                    m.content.trim() && (
                                      <Button
                                        size="icon"
                                        variant="ghost"
                                        className="save-response-artifact"
                                        aria-label={
                                          savedArtifactMessages.has(m.id)
                                            ? "Response saved as artifact"
                                            : "Save response as artifact"
                                        }
                                        title={
                                          savedArtifactMessages.has(m.id)
                                            ? "Saved to conversation artifacts"
                                            : "Save response as artifact"
                                        }
                                        disabled={
                                          !!savingArtifact ||
                                          savedArtifactMessages.has(m.id)
                                        }
                                        loading={savingArtifact === m.id}
                                        onClick={() =>
                                          void saveResponseArtifact(m)
                                        }
                                      >
                                        {savedArtifactMessages.has(m.id) ? (
                                          <Check size={13} />
                                        ) : (
                                          <BookmarkPlus size={13} />
                                        )}
                                      </Button>
                                    )}
                                  {m.role === "assistant" &&
                                    !m.incomplete &&
                                    (!m.runId ||
                                      completedRunIds.has(m.runId)) && (
                                      <Button
                                        size="icon"
                                        variant="ghost"
                                        aria-label="Branch from this reply"
                                        title="Branch from this reply"
                                        disabled={!!forkingMessage}
                                        loading={forkingMessage === m.id}
                                        onClick={() => void forkConversation(m)}
                                      >
                                        <GitFork size={13} />
                                      </Button>
                                    )}
                                  <Button
                                    size="icon"
                                    variant="ghost"
                                    aria-label="Copy message"
                                    onClick={() =>
                                      void navigator.clipboard
                                        .writeText(m.content)
                                        .catch((e) =>
                                          setToast({
                                            message: e.message,
                                            error: true,
                                          }),
                                        )
                                    }
                                  >
                                    <Copy size={12} />
                                  </Button>
                                </div>
                                <SavedMessageOutcome
                                  message={m}
                                  run={runs.find((r) => r.id === m.runId)}
                                />
                                <div className="markdown">
                                  <SafeMarkdown
                                    text={m.content}
                                    onLinkError={reportError}
                                  />
                                </div>
                                {m.role === "assistant" && (
                                  <RunVerification
                                    run={runs.find((r) => r.id === m.runId)}
                                  />
                                )}
                                {m.role === "assistant" && (
                                  <RunReceipt
                                    run={runs.find((r) => r.id === m.runId)}
                                  />
                                )}
                              </div>
                            </article>
                          ))}
                          {streamed && !hasStreamMessage && (
                            <article className="message message-assistant">
                              <div className="message-avatar">
                                <Orb />
                              </div>
                              <div className="message-body">
                                <div className="message-meta">
                                  <strong>Gemma</strong>
                                  <span className="stream-label">
                                    {working ? "Live output" : "Partial output"}
                                  </span>
                                  <RunModelLabel run={run} />
                                </div>
                                <div className="markdown">
                                  <SafeMarkdown
                                    text={streamed}
                                    onLinkError={reportError}
                                  />
                                </div>
                              </div>
                            </article>
                          )}
                          {working && !streamed && !hasStreamMessage && (
                            <div className="working-message">
                              <Orb />
                              <div>
                                <strong>
                                  {run?.status === "waiting_approval"
                                    ? "Waiting for your decision"
                                    : "Working on your request"}
                                </strong>
                                <RunModelLabel run={run} />
                                <span>
                                  {events
                                    .filter(
                                      (e) =>
                                        e.type !== "text" &&
                                        e.type !== "thinking" &&
                                        e.type !== "adk_event" &&
                                        e.type !== "generation_metrics" &&
                                        e.type !== "token_accounting" &&
                                        e.type !== "context_prepared",
                                    )
                                    .at(-1)?.title ||
                                    "Preparing the next step…"}
                                </span>
                              </div>
                              <LoaderCircle size={15} className="spin" />
                            </div>
                          )}
                          {approvals.map((a) => (
                            <ApprovalCard
                              key={a.id}
                              approval={a}
                              action={action}
                            />
                          ))}
                          {run?.error && (
                            <div className="notice error">
                              <AlertTriangle size={17} />
                              <div>
                                <strong>{friendlyStatus(run.status)}</strong>
                                <p>{run.error}</p>
                              </div>
                            </div>
                          )}
                          {run &&
                            !working &&
                            (run.status === "failed" ||
                              run.incomplete ||
                              run.verification === "unverified") && (
                              <RunTuning
                                key={run.id}
                                run={run}
                                action={action}
                              />
                            )}
                          {run?.status === "interrupted" && run.resumable && (
                            <div className="notice">
                              <ShieldCheck size={18} />
                              <div>
                                <strong>
                                  A saved workflow is ready to resume
                                </strong>
                                <p>
                                  Continue from its supported approval
                                  checkpoint.
                                </p>
                              </div>
                              <Button
                                onClick={() =>
                                  action("run.resume", { id: run.id })
                                }
                              >
                                <Play size={14} />
                                Resume
                              </Button>
                            </div>
                          )}
                          {run && !working && (
                            <div
                              className={`run-outcome outcome-${run.status}`}
                              role="status"
                              aria-live="polite"
                            >
                              {statusIcon(run.status)}
                              <span>{friendlyStatus(run.status)}</span>
                              <RunVerification run={run} />
                              <RunModelLabel run={run} />
                              {run.finishedAt && (
                                <small>
                                  {new Date(run.finishedAt).toLocaleTimeString(
                                    [],
                                    { hour: "numeric", minute: "2-digit" },
                                  )}
                                </small>
                              )}
                              <Button
                                variant="ghost"
                                size="small"
                                onClick={() => {
                                  setInspector(true);
                                  setInspectorTab("activity");
                                }}
                              >
                                View activity
                                <ChevronRight size={12} />
                              </Button>
                            </div>
                          )}
                          {!hasStreamMessage && <RunReceipt run={run} />}
                          <ConversationArtifacts
                            key={`${workspaceId}:${sessionId}`}
                            artifacts={conversationArtifacts}
                            action={action}
                            theme={state.settings.theme}
                            onReview={
                              canReview ? openArtifactReview : undefined
                            }
                          />
                        </div>
                      )}
                    </div>
                    <div className="composer-area">
                      {focusedRunId && (
                        <div className="notice" role="status">
                          <div>
                            <strong>Focused continuation</strong>
                            <p>
                              {focusValid
                                ? "Your next request carries exact prior user instructions, the verification contract, and recorded results. Previous actions are not replayed."
                                : "This source is unavailable or is no longer the latest stopped run. Choose an ordinary continuation or select the latest run in Context."}
                            </p>
                            <small>Source run: {focusedRunId}</small>
                          </div>
                          <Button
                            size="small"
                            disabled={sending}
                            onClick={() =>
                              composer.update({ focusedRunId: undefined })
                            }
                          >
                            Use ordinary continuation
                          </Button>
                        </div>
                      )}
                      {selectedProfile.effective && (
                        <div className="small muted" role="status">
                          Workspace profile:{" "}
                          {selectedProfile.effective.name ||
                            selectedProfile.effective.armId?.slice(0, 12) ||
                            "Qualified profile"}{" "}
                          · {selectedProfile.contextSize.toLocaleString()}{" "}
                          context tokens.{" "}
                          <button onClick={() => void navigate("lab")}>
                            Manage in Harness Lab
                          </button>
                        </div>
                      )}
                      {workspace && !readiness.ready && (
                        <div className="notice" role="status">
                          <span>{readiness.reason}</span>
                          <Button
                            size="small"
                            onClick={() =>
                              readiness.action === "profile"
                                ? void navigate("lab")
                                : readiness.action === "refresh"
                                  ? void action("model.refresh")
                                  : void navigate("models")
                            }
                          >
                            {readiness.action === "profile"
                              ? "Review profile"
                              : readiness.action === "refresh"
                                ? "Refresh models"
                                : "Choose model"}
                          </Button>
                        </div>
                      )}
                      {attachments.length > 0 && (
                        <div className="attachment-list">
                          {attachments.map((p) => (
                            <span key={p}>
                              <FileCode2 size={12} />
                              {p}
                              <button
                                aria-label={`Remove attachment ${p}`}
                                onClick={() =>
                                  setAttachments((a) =>
                                    a.filter((x) => x !== p),
                                  )
                                }
                              >
                                <X size={12} />
                              </button>
                            </span>
                          ))}
                        </div>
                      )}
                      <div
                        className={`composer ${working ? "composer-working" : ""}`}
                      >
                        <textarea
                          ref={composerRef}
                          value={prompt}
                          onChange={(e) => setPrompt(e.target.value)}
                          onKeyDown={(e) => {
                            if (
                              e.key === "Enter" &&
                              !e.shiftKey &&
                              !e.nativeEvent.isComposing
                            ) {
                              e.preventDefault();
                              void send();
                            }
                          }}
                          placeholder={
                            !workspace
                              ? "Choose a workspace to get started…"
                              : "Ask Gemma to work on something…"
                          }
                          aria-label="Message Gemma"
                          disabled={!workspace}
                          rows={2}
                        />
                        {checkVisible && (
                          <div className="composer-check" id="composer-check">
                            <label htmlFor="composer-check-input">
                              Check command
                            </label>
                            <input
                              id="composer-check-input"
                              ref={checkInputRef}
                              type="text"
                              value={checkText}
                              onChange={(e) => setCheckText(e.target.value)}
                              onKeyDown={(e) => {
                                if (
                                  e.key === "Enter" &&
                                  !e.nativeEvent.isComposing
                                ) {
                                  e.preventDefault();
                                  void send();
                                }
                              }}
                              placeholder="python3 -m unittest -v"
                              spellCheck={false}
                              autoCapitalize="off"
                              autoCorrect="off"
                              autoComplete="off"
                              aria-invalid={!check.ok}
                              aria-describedby="composer-check-hint"
                            />
                            <p
                              id="composer-check-hint"
                              className={check.ok ? undefined : "error-text"}
                              aria-live="polite"
                            >
                              {check.ok
                                ? "Gemma runs this read-only to confirm the task; the result shows on the run."
                                : check.error}
                            </p>
                          </div>
                        )}
                        <div className="composer-controls">
                          <div className="composer-tools">
                            <Button
                              size="icon"
                              variant="ghost"
                              aria-label="Attach workspace file"
                              onClick={() => setAttachmentModal(true)}
                              disabled={!workspace}
                            >
                              <Paperclip size={17} />
                            </Button>
                            <Button
                              size="icon"
                              variant="ghost"
                              aria-label="Review a plan or diff"
                              title="Review a plan or diff (/egm-review)"
                              onClick={() => launchReview({ text: "" })}
                              disabled={!canReview}
                            >
                              <FileSearch size={16} />
                            </Button>
                            {workspace && state.skills.length > 0 && (
                              <TurnSkillPicker
                                key={`${composer.selection().generation}:${effectiveAgentId}`}
                                workspaceId={workspaceId}
                                agentId={effectiveAgentId}
                                value={selectedTurnSkill}
                                disabled={
                                  working ||
                                  sending ||
                                  !!focusedRunId ||
                                  !!selectedProfile.effective
                                }
                                onChange={(skill) =>
                                  setTurnSkill(
                                    skill
                                      ? {
                                          skill,
                                          owner: composer.selection(),
                                          agentId: effectiveAgentId,
                                        }
                                      : undefined,
                                  )
                                }
                              />
                            )}
                            <button
                              type="button"
                              className={cn(
                                "composer-check-toggle",
                                checkActive && "active",
                                !focusedRunId && !check.ok && "invalid",
                              )}
                              aria-expanded={checkVisible}
                              aria-controls={
                                checkVisible ? "composer-check" : undefined
                              }
                              disabled={!workspace || !!focusedRunId}
                              title={
                                focusedRunId
                                  ? "A focused continuation keeps its source run's check."
                                  : checkActive
                                    ? `Check command: ${check.argv.join(" ")}`
                                    : "Add a command that confirms the task"
                              }
                              aria-label={checkActive ? "Check (on)" : "Check"}
                              onClick={() => {
                                if (checkVisible && check.ok)
                                  return setCheckOpen(false);
                                setCheckOpen(true);
                                requestAnimationFrame(() =>
                                  checkInputRef.current?.focus(),
                                );
                              }}
                            >
                              <ListChecks size={13} aria-hidden="true" />
                              Check
                              {checkActive && (
                                <span
                                  className="composer-check-dot"
                                  aria-hidden="true"
                                />
                              )}
                            </button>
                            <select
                              aria-label="Agent"
                              disabled={!!focusedRunId}
                              value={focusedRunId ? effectiveAgentId : agentId}
                              onChange={(e) => setAgentId(e.target.value)}
                            >
                              <option value="">Default agent</option>
                              {state.agents.map((a) => (
                                <option key={a.id} value={a.id}>
                                  {a.name}
                                </option>
                              ))}
                            </select>
                          </div>
                          <div className="composer-send">
                            <button
                              type="button"
                              className="composer-model"
                              aria-label="Model for this conversation"
                              aria-haspopup="dialog"
                              aria-expanded={modelPickerOpen}
                              disabled={!workspace || modelSaving}
                              title={modelLock || selectedModel}
                              onClick={(event) =>
                                openModelPicker(event.currentTarget)
                              }
                            >
                              <span>
                                {modelSaving
                                  ? "Saving model…"
                                  : selectedModel || "Choose model"}
                              </span>
                              <ChevronDown size={12} aria-hidden="true" />
                            </button>
                            {working ? (
                              <Button
                                size="icon"
                                variant="default"
                                aria-label="Stop generation"
                                onClick={() =>
                                  run && action("run.cancel", { id: run.id })
                                }
                                disabled={run?.status === "cancelling"}
                              >
                                <Square size={15} fill="currentColor" />
                              </Button>
                            ) : (
                              <Button
                                size="icon"
                                variant="default"
                                aria-label="Send message"
                                onClick={send}
                                disabled={!canSend}
                                loading={sending}
                              >
                                <ArrowUp size={20} />
                              </Button>
                            )}
                          </div>
                        </div>
                      </div>
                      <div className="composer-footer">
                        <span>
                          <ShieldCheck size={11} />
                          {!completionSelected
                            ? "Choose a completion model to chat"
                            : readOnly
                              ? "Read only"
                              : "Changes require approval"}
                        </span>
                        <span>
                          Enter to send <span className="dot-divider">·</span>{" "}
                          Shift + Enter for a new line
                        </span>
                      </div>
                      {workspace && (
                        <div className="draft-status small muted" role="status">
                          {draftStatus.error ? (
                            <>
                              <span>
                                Draft is kept in this window:{" "}
                                {draftStatus.error}
                              </span>
                              {draftStatus.conflict ? (
                                <Button
                                  size="small"
                                  variant="ghost"
                                  onClick={async () => {
                                    const owner = { ...composer.selection() },
                                      revision = composer.read().revision;
                                    if (
                                      !(await confirmAction({
                                        title: "Restore saved draft?",
                                        description:
                                          "This replaces this window’s draft with the saved version. Copy any text you want to keep first.",
                                        confirmLabel: "Restore saved draft",
                                        cancelLabel: "Keep current text",
                                      }))
                                    )
                                      return;
                                    if (
                                      !composer.isCurrent(owner) ||
                                      composer.read().revision !== revision
                                    )
                                      return;
                                    try {
                                      await composer.restore(owner);
                                    } catch (error) {
                                      setToast({
                                        message: (error as Error).message,
                                        error: true,
                                      });
                                    }
                                  }}
                                >
                                  Restore saved draft
                                </Button>
                              ) : (
                                <Button
                                  size="small"
                                  variant="ghost"
                                  onClick={() =>
                                    void composer.flush().catch(() => {})
                                  }
                                >
                                  Retry saving
                                </Button>
                              )}
                            </>
                          ) : !draftStatus.loaded ? (
                            "Restoring draft…"
                          ) : draftStatus.saving ? (
                            "Saving draft…"
                          ) : prompt || attachments.length ? (
                            "Draft saved on this Mac"
                          ) : null}
                        </div>
                      )}
                    </div>
                  </>
                )}
              </section>
            </main>
            {inspector && tab !== "video" && (
              <>
                <button
                  className="inspector-backdrop"
                  aria-label="Close inspector"
                  onClick={() => setInspector(false)}
                />
                <ResizeHandle
                  value={inspectorWidth}
                  onChange={setInspectorWidth}
                  min={265}
                  max={465}
                  reverse
                  label="Inspector width"
                />
                <aside className="inspector" aria-label="Execution inspector">
                  <div className="inspector-tabs">
                    {(
                      [
                        "activity",
                        "graph",
                        "context",
                        "plan",
                        "runtime",
                      ] as const
                    ).map((t) => (
                      <button
                        key={t}
                        className={inspectorTab === t ? "selected" : ""}
                        aria-pressed={inspectorTab === t}
                        onClick={() => setInspectorTab(t)}
                      >
                        {t[0].toUpperCase() + t.slice(1)}
                      </button>
                    ))}
                    <button
                      className="inspector-close"
                      aria-label="Close inspector"
                      onClick={() => setInspector(false)}
                    >
                      <X size={14} />
                    </button>
                  </div>
                  {inspectorTab === "context" || inspectorTab === "plan" ? (
                    <RunContext
                      run={run}
                      view={inspectorTab}
                      onFocus={
                        canFocusRun &&
                        draftStatus.loaded &&
                        !draftStatus.conflict &&
                        !sending
                          ? () => void chooseFocusedContinuation(run!)
                          : undefined
                      }
                    />
                  ) : inspectorTab === "graph" ? (
                    <RunGraph
                      run={run}
                      runs={runs}
                      history={events}
                      theme={state.settings.theme}
                      renderEvents={(related) => <EventList events={related} />}
                    />
                  ) : inspectorTab === "runtime" ? (
                    <div className="inspector-content">
                      <span className="eyebrow">MODEL & RUNTIME</span>
                      <div className="runtime-model">
                        <span className="entity-icon">
                          <Cpu size={22} />
                        </span>
                        <div>
                          <strong>{inspectedModelName}</strong>
                          <small>
                            {inspectedNative
                              ? `App-managed · ${inspectedRuntime}`
                              : state.runtime.version
                                ? `External Ollama ${state.runtime.version}`
                                : "External Ollama"}
                          </small>
                        </div>
                      </div>
                      <div className="detail-list">
                        <div>
                          <span>Availability</span>
                          <span>
                            {(
                              inspectedNative
                                ? nativeLoaded
                                : state.runtime.available
                            )
                              ? "Available"
                              : "Unavailable"}
                          </span>
                        </div>
                        <div>
                          <span>Host memory capacity</span>
                          <span>{formatBytes(state.runtime.memoryBytes)}</span>
                        </div>
                        <div>
                          <span>Requested context</span>
                          <span>
                            {(
                              run?.runtimeBinding?.contextTokens ||
                              selectedProfile.contextSize
                            ).toLocaleString()}{" "}
                            tokens
                          </span>
                        </div>
                        {typeof loadedContext === "number" &&
                          loadedContext > 0 && (
                            <div>
                              <span>Loaded context</span>
                              <span>
                                {loadedContext.toLocaleString()} tokens
                              </span>
                            </div>
                          )}
                        {typeof loadedModel?.size_vram === "number" &&
                          loadedModel.size_vram > 0 && (
                            <div>
                              <span>Runtime allocation</span>
                              <span>{formatBytes(loadedModel.size_vram)}</span>
                            </div>
                          )}
                        <div>
                          <span>Default step budget</span>
                          <span>{state.settings.maxSteps}</span>
                        </div>
                        <div>
                          <span>Model storage</span>
                          <span>{formatBytes(inspectedModel?.size)}</span>
                        </div>
                      </div>
                      {memoryGuidance && (
                        <p className="inspector-note memory-guidance">
                          {memoryGuidance}
                        </p>
                      )}
                      {measuredPerformance.length > 0 && (
                        <section className="runtime-performance">
                          <span className="eyebrow">MEASURED FOR THIS RUN</span>
                          <div className="detail-list">
                            {measuredPerformance.map((metric) => (
                              <div key={metric.label}>
                                <span>{metric.label}</span>
                                <span>{metric.value}</span>
                              </div>
                            ))}
                          </div>
                          <p className="inspector-note">
                            Decode speed measures token generation. Model time
                            is reported by inference; task elapsed also includes
                            tools and approvals.
                          </p>
                        </section>
                      )}
                      {inspectedRuntimeError && (
                        <p className="error-text">{inspectedRuntimeError}</p>
                      )}
                      <Button
                        className="full-width"
                        onClick={() => navigate("models")}
                      >
                        Manage models
                        <ArrowUpRight size={14} />
                      </Button>
                      <div className="inspector-note">
                        {measuredPerformance.length
                          ? "Host memory is capacity, not current utilization. Loaded context is reported separately from the requested setting."
                          : "Performance measurements appear when a run reports them. Host memory is capacity, not current utilization."}
                      </div>
                    </div>
                  ) : (
                    <div className="inspector-content">
                      <div className="inspector-heading">
                        <span className="eyebrow">EXECUTION HISTORY</span>
                        {run && (
                          <span className={`status-text status-${run.status}`}>
                            {statusIcon(run.status)}
                            {friendlyStatus(run.status)}
                          </span>
                        )}
                      </div>
                      {events.length ? (
                        <EventList key={sessionId} events={events} compact />
                      ) : (
                        <div className="inspector-empty">
                          <Activity size={26} />
                          <h3>Follow the work</h3>
                          <p>
                            See the tools Gemma uses, decisions that need you,
                            and what changed.
                          </p>
                          <div className="empty-timeline">
                            <i />
                            <span />
                            <i />
                            <span />
                            <i />
                          </div>
                        </div>
                      )}
                      {runFiles.length > 0 && (
                        <div className="inspector-artifacts">
                          <h3>From this run</h3>
                          {runFiles.map((a) => (
                            <button
                              key={a.id}
                              onClick={() =>
                                action("artifact.open", { id: a.id })
                              }
                            >
                              <FileBox size={15} />
                              <span>{a.name}</span>
                              <ArrowUpRight size={12} />
                            </button>
                          ))}
                        </div>
                      )}
                      <div className="inspector-bottom">
                        <ShieldCheck size={17} />
                        <p>
                          Every action leaves a record.
                          <br />
                          Review the details at any time.
                        </p>
                      </div>
                    </div>
                  )}
                </aside>
              </>
            )}
          </div>
        )}
      </div>
      <ChatModelPicker
        open={modelPickerOpen && useChatModelPicker}
        onOpenChange={(open) => {
          if (!open) setModelPickerOwner(undefined);
        }}
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          const trigger = modelReturnFocus.current;
          if (trigger?.isConnected && !trigger.matches(":disabled"))
            trigger.focus();
          else composerRef.current?.focus();
        }}
        runtimeLabel={runtimeLabel}
        selectedModel={modelLock ? selectedModel : explicitModel || ""}
        defaultModel={selectedProfile.model}
        defaultUnavailableReason={
          modelPickerOpen
            ? completionReadiness(
                state,
                selectedProfile.model,
                selectedRuntime,
                selectedProfile.contextSize,
              ).reason
            : undefined
        }
        models={pickerModels}
        lockedReason={modelLock}
        onSelect={(name) => void selectChatModel(name)}
        onManageModels={() => void navigate("models")}
      />
      {reviewTarget && (
        <ArtifactReview
          input={reviewTarget.input}
          workspaceId={reviewTarget.owner.workspaceId}
          sessionId={reviewTarget.owner.sessionId}
          model={reviewTarget.model}
          agentId={reviewTarget.agentId}
          chatModel={reviewTarget.chatModel}
          onClose={() => setReviewTarget(undefined)}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            const trigger = reviewReturnFocus.current;
            if (trigger?.isConnected) trigger.focus();
            else composerRef.current?.focus();
          }}
          onError={reportError}
          onSaved={(savedSessionId) => {
            const { owner, draftRevision, chatModel } = reviewTarget;
            if (!owner.sessionId)
              clearNewChatModel(owner.workspaceId, chatModel);
            if (composer.isCurrent(owner)) {
              if (draftRevision === composer.read().revision) setPrompt("");
              if (!owner.sessionId)
                selectConversation(owner.workspaceId, savedSessionId);
              sticky.current = true;
            }
            void refresh(true);
          }}
        />
      )}
      {toast && (
        <div
          className={`toast ${toast.error ? "toast-error" : ""}`}
          role={toast.error ? "alert" : "status"}
        >
          {toast.error ? <AlertTriangle size={17} /> : <Check size={17} />}
          <span>{toast.message}</span>
          <Button
            size="icon"
            variant="ghost"
            aria-label="Dismiss notification"
            onClick={() => setToast(null)}
          >
            <X size={14} />
          </Button>
        </div>
      )}
      <Modal
        open={approvalInbox && pendingApprovals.length > 0}
        onClose={() => setApprovalInbox(false)}
        title="Review pending actions"
        description="These actions are paused until you approve or deny them."
      >
        {pendingApprovals.map((a) => (
          <ApprovalCard key={a.id} approval={a} action={action} />
        ))}
      </Modal>
      <Modal
        open={workspaceModal}
        onClose={() => setWorkspaceModal(false)}
        title="Add a workspace"
        description="Choose the folder Gemma can work with. You can review changes before they are applied."
      >
        <form
          className="form-stack"
          onSubmit={(e) => {
            e.preventDefault();
            void addWorkspace();
          }}
        >
          <Button
            type="button"
            onClick={() => addWorkspace(true)}
            loading={workspaceBusy}
          >
            <FolderOpen size={17} />
            Choose folder on your Mac
          </Button>
          <div className="or-divider">
            <span />
            or enter a path
            <span />
          </div>
          <Field label="Folder path">
            <input
              required
              autoFocus
              value={workspacePath}
              onChange={(e) => setWorkspacePath(e.target.value)}
              placeholder="/Users/you/Projects/my-project"
            />
          </Field>
          <Field
            label="Workspace name"
            hint="Optional. Uses the folder name by default."
          >
            <input
              value={workspaceName}
              onChange={(e) => setWorkspaceName(e.target.value)}
              placeholder="My project"
            />
          </Field>
          <div className="modal-actions">
            <Button type="button" onClick={() => setWorkspaceModal(false)}>
              Cancel
            </Button>
            <Button
              variant="default"
              type="submit"
              disabled={!workspacePath.trim()}
              loading={workspaceBusy}
            >
              Add workspace
            </Button>
          </div>
        </form>
      </Modal>
      <Modal
        open={attachmentModal}
        onClose={() => setAttachmentModal(false)}
        title="Attach a workspace file"
        description="Use a path relative to the selected workspace (text files or PNG/JPEG/WebP/GIF images up to 2 MiB)."
      >
        <form
          className="form-stack"
          onSubmit={(e) => {
            e.preventDefault();
            if (attachmentPath.trim()) {
              setAttachments((a) =>
                Array.from(new Set([...a, attachmentPath.trim()])),
              );
              setAttachmentPath("");
              setAttachmentModal(false);
            }
          }}
        >
          <Field label="Relative file path">
            <input
              required
              autoFocus
              value={attachmentPath}
              onChange={(e) => setAttachmentPath(e.target.value)}
              placeholder="src/main.go or diagram.png"
            />
          </Field>
          <div className="modal-actions">
            <Button type="submit" variant="default">
              <Paperclip size={15} />
              Attach file
            </Button>
          </div>
        </form>
      </Modal>
      <Modal
        open={commandOpen}
        onClose={() => setCommandOpen(false)}
        title="Go somewhere"
        description="Switch views or open a recent conversation."
      >
        <div className="command-input">
          <Search size={17} />
          <input
            autoFocus
            placeholder="Search views and conversations…"
            value={commandQuery}
            onChange={(e) => setCommandQuery(e.target.value)}
          />
          <kbd>ESC</kbd>
        </div>
        <div className="command-results">
          {[
            ...navigation,
            ["settings", "Settings", Settings2] as const,
            ["lab", "Harness Lab", FlaskConical] as const,
          ]
            .filter(([, label]) =>
              label.toLowerCase().includes(commandQuery.toLowerCase()),
            )
            .map(([v, label, Icon]) => (
              <button key={v} onClick={() => navigate(v)}>
                <Icon size={17} />
                <span>{label}</span>
                <ArrowUpRight size={14} />
              </button>
            ))}
          {state.sessions
            .filter((s) =>
              s.title.toLowerCase().includes(commandQuery.toLowerCase()),
            )
            .slice(0, 8)
            .map((s) => (
              <button
                key={s.id}
                onClick={async () => {
                  if (!(await mayLeaveFile())) return;
                  selectConversation(s.workspaceId, s.id);
                  setView("chat");
                  setCommandOpen(false);
                  setCommandQuery("");
                  setTab("chat");
                }}
              >
                <MessageSquare size={17} />
                <span>{s.title}</span>
                <small>
                  {state.workspaces.find((w) => w.id === s.workspaceId)?.name}
                </small>
              </button>
            ))}
        </div>
      </Modal>
    </div>
  );
}
