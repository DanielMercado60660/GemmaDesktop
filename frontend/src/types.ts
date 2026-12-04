import type { ManagedRuntimeSnapshot } from "./lib/managedRuntime";

export interface Workspace {
  id: string;
  name: string;
  path: string;
  createdAt: string;
}
export interface Session {
  id: string;
  workspaceId: string;
  title: string;
  createdAt: string;
  updatedAt: string;
  parentSessionId?: string;
  parentMessageId?: string;
  parentRunId?: string;
  chatModel?: ChatModelPreference;
}
export interface ChatModelPreference {
  model: string;
  runtimeId: string;
}
export interface Message {
  id: string;
  sessionId: string;
  role: string;
  content: string;
  createdAt: string;
  runId?: string;
  incomplete?: boolean;
  sourceMessageId?: string;
  inherited?: boolean;
}
export interface Run {
  id: string;
  sessionId: string;
  workspaceId: string;
  status: string;
  model: string;
  runtimeBinding?: {
    runtimeId: string;
    backend: string;
    revision?: string;
    contextTokens?: number;
    artifactDigest?: string;
  };
  prompt: string;
  startedAt: string;
  finishedAt?: string;
  error?: string;
  agentId?: string;
  workflowId?: string;
  summary?: string;
  incomplete?: boolean;
  resumable?: boolean;
  receipt?: RunReceipt;
  verification?: "passed" | "unverified";
  usage?: {
    eval_count?: number;
    eval_duration?: number;
    prompt_eval_count?: number;
    prompt_eval_duration?: number;
    total_duration?: number;
  };
}
// Matches the host's run.start contract, which rejects unknown fields.
export interface VerificationContract {
  command: string[];
  workingDirectory: string;
  protectedPaths: string[];
  requireRegressionTest: boolean;
}
export interface ReceiptCommand {
  callId: string;
  tool?: string;
  status: string;
  executable: string;
  args?: string[];
  workingDirectory?: string;
  readOnly?: boolean;
  exitCode?: number;
  signal?: string;
  cancelled?: boolean;
  truncated?: boolean;
  durationMs?: number;
  error?: string;
  commandId?: string;
  image?: string;
  snapshotDigest?: string;
  dependencyDigest?: string;
  packageCount?: number;
  downloadedBytes?: number;
  lockHash?: string;
  publication?: string;
  workspaceChanged?: boolean;
  verificationPassed?: boolean;
  sourceDigest?: string;
  sourceDigestAfter?: string;
  contractDigest?: string;
  /** verify_task only: the host ran this completion check, not the model. */
  hostInitiated?: boolean;
  /** verify_task only: the journal no longer shows who started this check. */
  initiatorUnrecorded?: boolean;
  changes?: Array<{ path: string; beforeHash?: string; afterHash?: string }>;
}
export interface RunReceipt {
  source: string;
  toolCalls: number;
  failedTools: number;
  unresolvedTools: number;
  commands?: ReceiptCommand[];
  changes?: Array<{
    callId: string;
    tool: string;
    path: string;
    destination?: string;
    beforeHash?: string;
    afterHash?: string;
  }>;
  entriesLimited?: boolean;
  note?: string;
}
export interface Event {
  id: string;
  seq: number;
  runId: string;
  type: string;
  title: string;
  detail: string;
  createdAt: string;
  nodeId?: string;
  tool?: string;
  data?: unknown;
}
export interface Approval {
  id: string;
  runId: string;
  tool: string;
  arguments: unknown;
  reason: string;
  status: string;
  createdAt: string;
}
export interface Artifact {
  id: string;
  runId?: string;
  sessionId?: string;
  workspaceId: string;
  name: string;
  path?: string;
  mediaType: string;
  size: number;
  createdAt: string;
  source?: string;
  sourceMessageId?: string;
  sourceArtifactId?: string;
  rootArtifactId?: string;
  parentArtifactId?: string;
  before?: string;
  after?: string;
}
export interface Agent {
  id: string;
  name: string;
  instructions: string;
  model: string;
  runtimeId?: string;
  verificationFeedback?: boolean;
  harnessMechanisms?: {
    toolSet?: "all" | "inspect" | "coding" | "research";
    repeatedFailureFeedback?: boolean;
    streamRepetitionGuard?: boolean;
    thinkingCycleGuard?: boolean;
    thinkingBudgetGuard?: boolean;
    explorationReminder?: boolean;
    residentReadReuse?: boolean;
    duplicateResultProjection?: boolean;
    deferredToolDiscovery?: boolean;
  };
  maxSteps: number;
  mode: string;
  thinking?: "auto" | "on" | "off";
  maxOutputTokens?: number;
  temperature?: number;
  capabilityProfileId?: string;
}
export interface WorkflowNode {
  id: string;
  type: string;
  label: string;
  agentId?: string;
  prompt?: string;
  condition?: string;
  position: { x: number; y: number };
}
export interface WorkflowEdge {
  id: string;
  source: string;
  target: string;
  label?: string;
  condition?: string;
}
export interface Workflow {
  id: string;
  revision?: string;
  name: string;
  description: string;
  nodes: WorkflowNode[];
  edges: WorkflowEdge[];
}
export interface Model {
  name: string;
  size: number;
  digest: string;
  family: string;
  parameterSize: string;
  quantization: string;
  capabilities?: string[];
  loaded?: boolean;
  remote?: boolean;
  contextLength?: number;
  loadedContextLength?: number;
  runner?: string;
}
export interface Pull {
  state?: string;
  name?: string;
  model?: string;
  status?: string;
  completed?: number;
  total?: number;
  error?: string;
}
export interface Runtime {
  ownership?: string;
  modelStore?: string;
  available: boolean;
  version: string;
  error?: string;
  memoryBytes?: number;
  models?: Array<{
    name: string;
    model?: string;
    size_vram?: number;
    context_length?: number;
  }>;
  pulls?: Pull[];
  [key: string]: unknown;
}
export interface Settings {
  ollamaUrl: string;
  defaultModel: string;
  defaultCompletionRuntimeId?: string;
  contextSize: number;
  maxSteps: number;
  mode: string;
  theme: string;
}
export interface MCPServer {
  id: string;
  name: string;
  transport: string;
  command?: string;
  args?: string[];
  url?: string;
  enabled: boolean;
  status: string;
  error?: string;
  oauth?: {
    issuer: string;
    authorizationEndpoint: string;
    tokenEndpoint: string;
    clientId: string;
    scopes: string[];
  };
  tools?: Array<{ name: string; description?: string; inputSchema?: unknown }>;
}
export interface Skill {
  id: string;
  name: string;
  description: string;
  path: string;
  digest?: string;
  fileCount?: number;
  totalBytes?: number;
  sourcePath?: string;
  files?: Array<{ path: string; bytes: number; sha256: string }>;
  bytes?: number;
}
export interface EvaluationResult {
  agentId: string;
  agentName: string;
  task: string;
  status: string;
  content: string;
  error?: string;
  durationMs: number;
  usage?: unknown;
  toolCalls: number;
}
export interface Experiment {
  id: string;
  status: string;
  createdAt: string;
  results?: EvaluationResult[];
  inputDigest?: string;
  qualification?: string;
  error?: string;
  [key: string]: unknown;
}
export interface State {
  entityCursor?: number;
  liveCursor?: string;
  effectiveProfiles?: Array<{
    workspaceId: string;
    agentId: string;
    armId?: string;
    revisionId?: string;
    promotionId?: string;
    name?: string;
    model?: string;
    runtimeId?: string;
    contextSize?: number;
    status?: string;
    error?: string;
    generation?: Record<string, unknown>;
  }>;
  managedRuntime?: ManagedRuntimeSnapshot;
  workspaces: Workspace[];
  sessions: Session[];
  runs: Run[];
  agents: Agent[];
  workflows: Workflow[];
  models: Model[];
  artifacts: Artifact[];
  approvals: Approval[];
  tools: MCPServer[];
  skills: Skill[];
  settings: Settings;
  runtime: Runtime;
  events: Event[];
  experiments: Experiment[];
}
export const emptyState: State = {
  workspaces: [],
  sessions: [],
  runs: [],
  agents: [],
  workflows: [],
  models: [],
  artifacts: [],
  approvals: [],
  tools: [],
  skills: [],
  events: [],
  experiments: [],
  settings: {
    ollamaUrl: "http://127.0.0.1:11434",
    defaultModel: "gemma4:12b-mlx",
    contextSize: 32768,
    maxSteps: 40,
    mode: "approval",
    theme: "dark",
  },
  runtime: { available: false, version: "" },
};
export const activeStatuses = new Set([
  "queued",
  "running",
  "waiting_approval",
  "cancelling",
]);
