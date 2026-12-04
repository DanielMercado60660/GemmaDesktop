import { useRef, useState } from "react";
import { ChevronRight, FileBox, FileText } from "lucide-react";
import type { Action } from "../management/shared";
import type { Artifact } from "../types";
import { artifactVersionLabel } from "../lib/artifactPreview";
import ArtifactPreviewDialog from "./ArtifactPreviewDialog";
import { Button, formatBytes } from "./ui";

const INITIAL_ARTIFACT_COUNT = 4;

export default function ConversationArtifacts({
  artifacts,
  action,
  theme,
  onReview,
}: {
  artifacts: Artifact[];
  action: Action;
  theme: string;
  onReview?: (artifact: Artifact) => void;
}) {
  const [selected, setSelected] = useState("");
  const [expanded, setExpanded] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  if (!artifacts.length) return null;

  const visibleArtifacts = expanded
    ? artifacts
    : artifacts.slice(0, INITIAL_ARTIFACT_COUNT);
  return (
    <section
      className="conversation-artifacts"
      aria-label="Conversation artifacts"
    >
      <div className="conversation-artifacts-heading">
        <h2>Artifacts</h2>
        {artifacts.length > INITIAL_ARTIFACT_COUNT && (
          <Button
            size="small"
            variant="ghost"
            aria-expanded={expanded}
            onClick={() => setExpanded((current) => !current)}
          >
            {expanded ? "Show fewer" : `Show all ${artifacts.length}`}
          </Button>
        )}
      </div>
      <ul className="conversation-artifacts-list">
        {visibleArtifacts.map((artifact) => {
          const isReview = artifact.source === "egm_review";
          const Icon =
            isReview || artifact.mediaType?.startsWith("text/")
              ? FileText
              : FileBox;
          return (
            <li key={artifact.id}>
              <button
                type="button"
                className="conversation-artifact"
                aria-label={`Preview ${artifact.name}${artifact.parentArtifactId ? ` · ${artifactVersionLabel(artifact)}` : ""}`}
                onClick={(event) => {
                  trigger.current = event.currentTarget;
                  setSelected(artifact.id);
                }}
              >
                <span className="conversation-artifact-icon">
                  <Icon size={16} aria-hidden="true" />
                </span>
                <span className="conversation-artifact-copy">
                  <strong title={artifact.name}>{artifact.name}</strong>
                  <small>
                    {artifact.parentArtifactId
                      ? artifactVersionLabel(artifact)
                      : isReview
                        ? "Gemma review"
                        : artifact.mediaType?.split(";")[0] || "File"}
                    {" · "}
                    {formatBytes(artifact.size)}
                  </small>
                </span>
                <ChevronRight
                  className="conversation-artifact-arrow"
                  size={14}
                  aria-hidden="true"
                />
              </button>
            </li>
          );
        })}
      </ul>
      <ArtifactPreviewDialog
        artifact={artifacts.find((artifact) => artifact.id === selected)}
        artifacts={artifacts}
        action={action}
        theme={theme}
        onClose={() => setSelected("")}
        onSelect={setSelected}
        onReview={onReview}
        triggerRef={trigger}
      />
    </section>
  );
}
