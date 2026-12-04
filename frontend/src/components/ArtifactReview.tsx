import { useEffect, useRef, useState } from "react";
import { FileSearch, ShieldCheck } from "lucide-react";
import { api } from "../bridge";
import type { ChatModelPreference, Session } from "../types";
import { SafeMarkdown } from "./ChatPrimitives";
import { Button, Field, Modal } from "./ui";

export type ReviewInput =
  | { text: string }
  | { artifactId: string; name: string };

interface ReviewResult {
  content: string;
  model: string;
  artifactId: string;
}

type ReviewOutcome =
  | (ReviewResult & { status: "completed" })
  | { status: "cancelled" };

type ReviewKey = { reviewId: string; sessionId: string };

type ReviewAttempt = { stopRequested: boolean; key?: ReviewKey };

export default function ArtifactReview({
  input,
  workspaceId,
  sessionId,
  agentId,
  model,
  chatModel,
  onClose,
  onCloseAutoFocus,
  onSaved,
  onError,
}: {
  input: ReviewInput;
  workspaceId: string;
  sessionId: string;
  agentId?: string;
  model: string;
  chatModel?: ChatModelPreference;
  onClose: () => void;
  onCloseAutoFocus: (event: Event) => void;
  onSaved: (sessionId: string) => void;
  onError: (message: string) => void;
}) {
  const [text, setText] = useState("text" in input ? input.text : "");
  const [result, setResult] = useState<ReviewResult>();
  const [error, setError] = useState("");
  const [phase, setPhase] = useState<
    "idle" | "running" | "stopping" | "cancelled"
  >("idle");
  const pending = useRef<ReviewAttempt | undefined>(undefined);
  const closed = useRef(false);
  const reviewSession = useRef(sessionId);
  const reviewText = useRef<HTMLTextAreaElement>(null);
  const runButton = useRef<HTMLButtonElement>(null);
  const artifact = "artifactId" in input ? input : undefined;
  const busy = phase === "running" || phase === "stopping";

  useEffect(() => {
    if (phase === "cancelled" && !closed.current) {
      (reviewText.current ?? runButton.current)?.focus();
    }
  }, [phase]);

  function close() {
    closed.current = true;
    onClose();
  }

  async function cancel(attempt: ReviewAttempt, key: ReviewKey) {
    try {
      await api("egm.review.cancel", key);
    } catch (err) {
      if (pending.current !== attempt) return;
      attempt.stopRequested = false;
      setPhase("running");
      const detail = err instanceof Error ? err.message : String(err);
      const message = `Could not stop review: ${detail}`;
      if (closed.current) onError(message);
      else setError(message);
    }
  }

  function stopReview() {
    const attempt = pending.current;
    if (!attempt || attempt.stopRequested) return;
    attempt.stopRequested = true;
    setPhase("stopping");
    setError("");
    if (attempt.key) void cancel(attempt, attempt.key);
  }

  async function review() {
    if (pending.current || (!artifact && !text.trim())) return;
    const attempt: ReviewAttempt = { stopRequested: false };
    pending.current = attempt;
    setPhase("running");
    setError("");
    let cancelled = false;
    try {
      if (!reviewSession.current) {
        const session = await api<Session>("session.create", {
          workspaceId,
          title: "Artifact review",
          ...(chatModel ? { chatModel } : {}),
        });
        reviewSession.current = session.id;
      }
      if (attempt.stopRequested) {
        cancelled = true;
        return;
      }
      const { reviewId } = await api<{ reviewId: string }>("egm.review.start", {
        sessionId: reviewSession.current,
        ...(agentId ? { agentId } : {}),
        model,
        ...(artifact ? { artifactId: artifact.artifactId } : { text }),
      });
      const key = { reviewId, sessionId: reviewSession.current };
      attempt.key = key;
      if (attempt.stopRequested) void cancel(attempt, key);
      const outcome = await api<ReviewOutcome>("egm.review.wait", key);
      if (outcome.status === "cancelled") {
        cancelled = true;
        setError("");
        return;
      }
      if (!closed.current) setResult(outcome);
      onSaved(reviewSession.current);
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      if (closed.current) onError(`Review failed: ${message}`);
      else setError(message);
    } finally {
      pending.current = undefined;
      setPhase(cancelled ? "cancelled" : "idle");
    }
  }

  return (
    <Modal
      open
      onClose={close}
      onCloseAutoFocus={onCloseAutoFocus}
      title="Review with Gemma"
      description="Get a second look at a plan, spec, or diff in a fresh local session."
      wide
    >
      {result ? (
        <div className="artifact-review-result">
          <div className="artifact-review-meta" role="status">
            <ShieldCheck size={15} aria-hidden="true" />
            <span>Saved to conversation artifacts</span>
            <small>{result.model}</small>
          </div>
          <div className="markdown artifact-review-report">
            <SafeMarkdown text={result.content} onLinkError={onError} />
          </div>
          <div className="modal-actions">
            <Button onClick={close}>Done</Button>
          </div>
        </div>
      ) : (
        <form
          className="form-stack"
          onSubmit={(event) => {
            event.preventDefault();
            void review();
          }}
        >
          {artifact ? (
            <div className="artifact-review-source">
              <FileSearch size={18} aria-hidden="true" />
              <span>{artifact.name}</span>
            </div>
          ) : (
            <Field label="Text to review">
              <textarea
                ref={reviewText}
                autoFocus
                rows={8}
                value={text}
                onChange={(event) => setText(event.target.value)}
                disabled={busy}
                placeholder="Paste a plan, spec, or diff"
              />
            </Field>
          )}
          <div className="artifact-review-meta">
            <ShieldCheck size={15} aria-hidden="true" />
            <span>Artifact only · no chat history or tools</span>
            <small>{model}</small>
          </div>
          {error && (
            <p className="error-text" role="alert">
              {error}
            </p>
          )}
          {phase === "running" && (
            <p role="status">
              Gemma is reviewing. You can close this window and find the result
              in conversation artifacts when it’s ready.
            </p>
          )}
          {phase === "stopping" && <p role="status">Stopping review…</p>}
          {phase === "cancelled" && <p role="status">Review stopped.</p>}
          <div className="modal-actions">
            <Button type="button" onClick={close}>
              {busy ? "Close" : "Cancel"}
            </Button>
            {busy ? (
              <Button
                type="button"
                onClick={stopReview}
                loading={phase === "stopping"}
              >
                Stop review
              </Button>
            ) : (
              <Button
                type="submit"
                variant="default"
                ref={runButton}
                disabled={!artifact && !text.trim()}
              >
                Run review
              </Button>
            )}
          </div>
        </form>
      )}
    </Modal>
  );
}
