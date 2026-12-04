import {
  lazy,
  Suspense,
  useEffect,
  useRef,
  useState,
  type RefObject,
} from "react";
import {
  Check,
  Copy,
  Download,
  ExternalLink,
  FolderOpen,
  ListChecks,
  Pencil,
} from "lucide-react";
import { api } from "../bridge";
import type { Action } from "../management/shared";
import type { Artifact } from "../types";
import {
  artifactContent,
  artifactMarkdown,
  artifactVersionLabel,
  artifactVersions,
  createArtifactLoader,
  type ArtifactPreviewState,
} from "../lib/artifactPreview";
import { SafeMarkdown } from "./ChatPrimitives";
import { Button, Field, Modal, formatBytes } from "./ui";

const CodeEditor = lazy(() => import("./CodeEditor"));

export default function ArtifactPreviewDialog({
  artifact,
  artifacts,
  action,
  theme,
  onClose,
  onSelect,
  onReview,
  triggerRef,
}: {
  artifact?: Artifact;
  artifacts: Artifact[];
  action: Action;
  theme: string;
  onClose: () => void;
  onSelect: (id: string) => void;
  onReview?: (artifact: Artifact) => void;
  triggerRef: RefObject<HTMLButtonElement | null>;
}) {
  const id = artifact?.id ?? "";
  const [preview, setPreview] = useState<ArtifactPreviewState>({
    status: "idle",
    id: "",
  });
  const [linkError, setLinkError] = useState("");
  const [copiedId, setCopiedId] = useState("");
  const [compareTo, setCompareTo] = useState("");
  const [comparison, setComparison] = useState<ArtifactPreviewState>({
    status: "idle",
    id: "",
  });
  const [draft, setDraft] = useState<{ id: string; content: string }>();
  const [savingRevision, setSavingRevision] = useState(false);
  const [exportState, setExportState] = useState<{
    id: string;
    status: "pending" | "saved" | "error";
    message?: string;
  }>();
  const currentId = useRef(id);
  currentId.current = id;
  const handingOff = useRef(false);
  const [loader] = useState(() =>
    createArtifactLoader(
      (artifactId) => api<Artifact>("artifact.get", { id: artifactId }),
      setPreview,
    ),
  );
  const [comparisonLoader] = useState(() =>
    createArtifactLoader(
      (artifactId) => api<Artifact>("artifact.get", { id: artifactId }),
      setComparison,
    ),
  );
  const versions = artifact ? artifactVersions(artifact, artifacts) : [];
  const compareId = versions.some(
    (version) => version.id === compareTo && version.id !== id,
  )
    ? compareTo
    : "";
  useEffect(() => {
    setLinkError("");
    setCopiedId("");
    void loader.select(id);
    return loader.invalidate;
  }, [loader, id]);
  useEffect(() => {
    void comparisonLoader.select(compareId);
    return comparisonLoader.invalidate;
  }, [comparisonLoader, compareId]);

  const selectedPreview = preview.id === id ? preview : undefined;
  const details =
    selectedPreview?.status === "ready" ? selectedPreview.artifact : undefined;
  const contents = artifactContent(details);
  const markdown = artifactMarkdown(details);
  const selectedComparison =
    comparison.id === compareId ? comparison : undefined;
  const comparisonText =
    selectedComparison?.status === "ready"
      ? artifactMarkdown(selectedComparison.artifact)
      : undefined;
  const comparisonError =
    selectedComparison?.status === "error"
      ? selectedComparison.error
      : selectedComparison?.status === "ready" && comparisonText === undefined
        ? "This version has no stored Markdown to compare."
        : "";
  const waitingForComparison =
    compareId && comparisonText === undefined && !comparisonError;
  const selectedDraft = draft?.id === id ? draft : undefined;
  const selectedExport = exportState?.id === id ? exportState : undefined;
  const showingDiff = contents.kind === "diff" || !!compareId;
  const before = contents.kind === "diff" ? contents.before : "";
  const after = contents.kind !== "none" ? contents.after : "";
  const reviewable =
    onReview &&
    details &&
    details.source !== "egm_review" &&
    (before.trim() || after.trim()) &&
    before.length + after.length <= 32 * 1024 &&
    new TextEncoder().encode(before + after).byteLength <= 32 * 1024;
  const revisionError =
    selectedDraft &&
    (selectedDraft.content.length > 128 * 1024 ||
      selectedDraft.content.includes("\0") ||
      new TextEncoder().encode(selectedDraft.content).byteLength > 128 * 1024);

  function close() {
    setCompareTo("");
    setDraft(undefined);
    setExportState(undefined);
    onClose();
  }

  async function exportMarkdown() {
    setExportState({ id, status: "pending" });
    try {
      const result = await api<{ cancelled?: boolean; path?: string }>(
        "artifact.export",
        { id },
      );
      if (!result.cancelled && !result.path)
        throw new Error("The export returned no destination.");
      if (currentId.current === id)
        setExportState(
          result.cancelled
            ? undefined
            : { id, status: "saved", message: result.path },
        );
    } catch (error) {
      if (currentId.current === id)
        setExportState({
          id,
          status: "error",
          message: (error as Error).message,
        });
    }
  }

  async function saveRevision(content: string) {
    setSavingRevision(true);
    try {
      const saved = await action<Artifact>("artifact.revise", { id, content });
      if (saved?.id && currentId.current === id) {
        setDraft(undefined);
        setCompareTo(id);
        onSelect(saved.id);
      }
    } finally {
      setSavingRevision(false);
    }
  }

  return (
    <Modal
      open={!!artifact}
      onClose={close}
      title={artifact?.name || "Artifact"}
      description={
        artifact?.source === "egm_review" ? "Gemma review" : undefined
      }
      wide={contents.kind !== "none"}
      onCloseAutoFocus={(event) => {
        event.preventDefault();
        if (!handingOff.current) triggerRef.current?.focus();
        handingOff.current = false;
      }}
    >
      <div className="detail-list">
        {artifact?.path && (
          <div>
            <span>Location</span>
            <code className="break-all">{artifact.path}</code>
          </div>
        )}
        <div>
          <span>Media type</span>
          <span>{artifact?.mediaType || "Unknown"}</span>
        </div>
        <div>
          <span>Size</span>
          <span>{formatBytes(artifact?.size)}</span>
        </div>
        {artifact?.runId && (
          <div>
            <span>Run</span>
            <code>{artifact.runId}</code>
          </div>
        )}
      </div>
      {versions.length > 1 && (
        <div className="form-grid artifact-version-controls">
          <Field label="Version">
            <select
              value={id}
              disabled={!!selectedDraft}
              onChange={(event) => {
                setCompareTo("");
                onSelect(event.target.value);
              }}
            >
              {versions.map((version) => (
                <option key={version.id} value={version.id}>
                  {artifactVersionLabel(version)}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Compare with">
            <select
              value={compareId}
              disabled={!!selectedDraft}
              onChange={(event) => setCompareTo(event.target.value)}
            >
              <option value="">Choose a version</option>
              {versions
                .filter((version) => version.id !== id)
                .map((version) => (
                  <option key={version.id} value={version.id}>
                    {artifactVersionLabel(version)}
                  </option>
                ))}
            </select>
          </Field>
        </div>
      )}
      {id && (!selectedPreview || selectedPreview.status === "loading") && (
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
          <Button onClick={() => void loader.select(id)}>Retry</Button>
        </div>
      )}
      {selectedPreview?.status === "ready" && contents.kind === "none" && (
        <p className="muted">
          {artifact?.path
            ? "Open or reveal this file to inspect it."
            : "No inline preview is available."}
        </p>
      )}
      {!selectedDraft && waitingForComparison && (
        <p role="status">Loading the comparison version…</p>
      )}
      {!selectedDraft && comparisonError && (
        <div className="notice error" role="alert">
          <p>{comparisonError}</p>
          <Button onClick={() => void comparisonLoader.select(compareId)}>
            Retry
          </Button>
        </div>
      )}
      {!selectedDraft && markdown !== undefined && !showingDiff && (
        <div className="artifact-markdown markdown">
          <SafeMarkdown text={markdown} onLinkError={setLinkError} />
        </div>
      )}
      {!selectedDraft &&
        !waitingForComparison &&
        !comparisonError &&
        details &&
        contents.kind !== "none" &&
        (showingDiff || markdown === undefined) && (
          <div className="artifact-editor">
            <Suspense
              fallback={
                <p className="muted" role="status">
                  Opening preview…
                </p>
              }
            >
              <CodeEditor
                key={`${details.id}-${compareId}`}
                path={details.path || details.name}
                value={contents.after}
                original={
                  compareId
                    ? comparisonText
                    : contents.kind === "diff"
                      ? contents.before
                      : undefined
                }
                readOnly
                theme={theme}
              />
            </Suspense>
          </div>
        )}
      {selectedDraft && (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            if (
              !savingRevision &&
              !revisionError &&
              selectedDraft.content !== markdown
            )
              void saveRevision(selectedDraft.content);
          }}
        >
          <Field
            label="Revision Markdown"
            hint="Saving creates a new version of this artifact."
          >
            <textarea
              rows={12}
              autoFocus
              disabled={savingRevision}
              value={selectedDraft.content}
              onChange={(event) =>
                setDraft({ id, content: event.target.value })
              }
            />
          </Field>
          {revisionError && (
            <p role="alert">Enter UTF-8 Markdown of up to 128 KiB.</p>
          )}
          <div className="modal-actions">
            <Button
              type="button"
              disabled={savingRevision}
              onClick={() => setDraft(undefined)}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              variant="default"
              disabled={!!revisionError || selectedDraft.content === markdown}
              loading={savingRevision}
            >
              Save revision
            </Button>
          </div>
        </form>
      )}
      {linkError && <p role="alert">{linkError}</p>}
      {selectedExport?.status === "error" && (
        <p role="alert">{selectedExport.message}</p>
      )}
      {selectedExport?.status === "saved" && (
        <p role="status">Saved to {selectedExport.message}</p>
      )}
      {!selectedDraft &&
        (artifact?.path || reviewable || markdown !== undefined) && (
          <div className="modal-actions">
            {markdown !== undefined && (
              <>
                <Button onClick={() => setDraft({ id, content: markdown })}>
                  <Pencil size={15} />
                  Create revision
                </Button>
                <Button
                  onClick={async () => {
                    setLinkError("");
                    try {
                      await navigator.clipboard.writeText(markdown);
                      setCopiedId(id);
                    } catch (err) {
                      setLinkError((err as Error).message);
                    }
                  }}
                >
                  {copiedId === id ? <Check size={15} /> : <Copy size={15} />}
                  {copiedId === id ? "Copied" : "Copy Markdown"}
                </Button>
                <Button
                  loading={selectedExport?.status === "pending"}
                  onClick={() => void exportMarkdown()}
                >
                  <Download size={15} />
                  Save As…
                </Button>
              </>
            )}
            {reviewable && artifact && onReview && (
              <Button
                onClick={() => {
                  handingOff.current = true;
                  close();
                  onReview(artifact);
                }}
              >
                <ListChecks size={15} />
                Review in Gemma
              </Button>
            )}
            {artifact?.path && (
              <>
                <Button onClick={() => action("artifact.reveal", { id })}>
                  <FolderOpen size={15} />
                  Show in Finder
                </Button>
                <Button
                  variant="default"
                  onClick={() => action("artifact.open", { id })}
                >
                  Open file
                  <ExternalLink size={15} />
                </Button>
              </>
            )}
          </div>
        )}
    </Modal>
  );
}
