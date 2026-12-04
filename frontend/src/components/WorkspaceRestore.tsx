import { useRef, useState } from "react";
import { History } from "lucide-react";
import { api } from "../bridge";
import { useConfirmation } from "./Confirmation";
import { Button, Modal } from "./ui";

type RestoreFile = {
  path: string;
  action: "restore" | "recreate" | "remove" | "unchanged" | "conflict";
  currentHash: string;
  expectedHash: string;
  targetHash: string;
  conflict?: string;
};
type RestoreReceipt = {
  id: string;
  sessionId: string;
  status: string;
  error?: string;
};
type RestorePlan = {
  revision: string;
  files: RestoreFile[];
  unsupported: Array<{ tool: string; paths: string[] | null; reason: string }>;
  canApply: boolean;
  recovery?: RestoreReceipt;
};

const actionLabels: Record<RestoreFile["action"], string> = {
  restore: "Restore text",
  recreate: "Recreate deleted file",
  remove: "Remove file created after the fork",
  unchanged: "Already at the fork revision",
  conflict: "Conflict",
};

export default function WorkspaceRestore({
  sessionId,
  busy,
}: {
  sessionId: string;
  busy: boolean;
}) {
  const ask = useConfirmation();
  const trigger = useRef<HTMLButtonElement>(null);
  const request = useRef(0);
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);
  const [working, setWorking] = useState(false);
  const [plan, setPlan] = useState<RestorePlan>();
  const [error, setError] = useState("");
  const [receipt, setReceipt] = useState<RestoreReceipt>();

  async function refresh() {
    const generation = ++request.current;
    setPending(true);
    setError("");
    try {
      const next = await api<RestorePlan>("restore.preview", { sessionId });
      if (generation === request.current) setPlan(next);
    } catch (err) {
      if (generation === request.current) {
        setPlan(undefined);
        setError((err as Error).message);
      }
    } finally {
      if (generation === request.current) setPending(false);
    }
  }

  function close() {
    request.current++;
    setOpen(false);
    setPending(false);
  }

  async function apply(recovery?: RestoreReceipt) {
    const revision = plan?.revision;
    const accepted = await ask({
      title: recovery
        ? "Recover interrupted restore?"
        : "Restore the reviewed workspace files?",
      description: recovery
        ? "Gemma Desktop will roll back the interrupted file operation wherever the recorded hashes still match."
        : "This will apply the reviewed file changes. Gemma Desktop will stop if the workspace has changed since this preview.",
      confirmLabel: recovery ? "Recover restore" : "Restore files",
      danger: true,
    });
    if (!accepted) return;
    setWorking(true);
    setError("");
    try {
      setReceipt(
        await api<RestoreReceipt>(
          recovery ? "restore.recover" : "restore.apply",
          {
            sessionId,
            confirmed: true,
            ...(recovery ? { id: recovery.id } : { revision }),
          },
        ),
      );
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setWorking(false);
    }
  }

  return (
    <>
      <Button
        ref={trigger}
        size="small"
        disabled={busy || working}
        onClick={() => {
          setOpen(true);
          void refresh();
        }}
      >
        <History size={14} />
        Preview workspace restore
      </Button>
      <Modal
        open={open}
        wide
        title="Restore workspace files"
        description="Review the recorded file changes after the fork point in the parent conversation."
        onClose={close}
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          trigger.current?.focus();
        }}
      >
        {pending && (
          <p role="status">Checking the recorded changes and current files…</p>
        )}
        {error && (
          <p className="notice error" role="alert">
            {error}
          </p>
        )}
        {receipt?.status === "applied" && (
          <p role="status">Workspace files restored.</p>
        )}
        {receipt?.status === "rolled_back" && (
          <p role="status">Interrupted restore rolled back.</p>
        )}
        {receipt?.error && !plan?.recovery && (
          <p className="notice error" role="alert">
            {receipt.error}
          </p>
        )}
        {plan?.recovery && (
          <div className="notice error" role="alert">
            <p>A previous restore needs recovery. {plan.recovery.error}</p>
            {plan.recovery.sessionId !== sessionId && (
              <p>
                Open the conversation that started it to recover those files.
              </p>
            )}
          </div>
        )}
        {plan && !pending && !plan.recovery && (
          <>
            {!plan.files.length && (
              <p>No restorable text changes were recorded after the fork.</p>
            )}
            {plan.files.map((file) => (
              <div key={file.path} className="restore-file">
                <div>
                  <code>{file.path}</code>{" "}
                  <strong>{actionLabels[file.action]}</strong>
                </div>
                <div className="restore-hashes">
                  <span>
                    Current{" "}
                    <code title={file.currentHash}>
                      {file.currentHash.slice(0, 12) || "Missing"}
                    </code>
                  </span>
                  <span>
                    Last recorded{" "}
                    <code title={file.expectedHash}>
                      {file.expectedHash.slice(0, 12) || "Missing"}
                    </code>
                  </span>
                  <span>
                    Fork revision{" "}
                    <code title={file.targetHash}>
                      {file.targetHash.slice(0, 12) || "Missing"}
                    </code>
                  </span>
                </div>
                {file.conflict && <p className="error-text">{file.conflict}</p>}
              </div>
            ))}
            {!!plan.unsupported.length && (
              <details className="restore-file" open>
                <summary>Excluded effects ({plan.unsupported.length})</summary>
                <ul>
                  {plan.unsupported.map((notice, index) => (
                    <li key={`${notice.tool}-${index}`}>
                      <strong>{notice.tool}</strong>
                      {!!notice.paths?.length &&
                        ` ${notice.paths.join(", ")}`}{" "}
                      · {notice.reason}
                    </li>
                  ))}
                </ul>
              </details>
            )}
          </>
        )}
        <div className="modal-actions">
          <Button disabled={pending || working} onClick={() => void refresh()}>
            Refresh preview
          </Button>
          {plan?.recovery?.sessionId === sessionId ? (
            <Button
              variant="danger"
              disabled={pending || working}
              onClick={() => void apply(plan.recovery)}
            >
              Recover interrupted restore
            </Button>
          ) : (
            <Button
              variant="danger"
              disabled={pending || working || !plan?.canApply}
              onClick={() => void apply()}
            >
              Review and restore
            </Button>
          )}
        </div>
      </Modal>
    </>
  );
}
