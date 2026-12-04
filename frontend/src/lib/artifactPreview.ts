import type { Artifact, Run } from "../types";

export type ArtifactPreviewState =
  | { status: "idle"; id: "" }
  | { status: "loading"; id: string }
  | { status: "ready"; id: string; artifact: Artifact }
  | { status: "error"; id: string; error: string };

// Retain only the selected artifact's contents. Polling metadata must never
// overwrite a fetched snapshot, and late selection responses cannot replace it.
export function createArtifactLoader(
  fetchArtifact: (id: string) => Promise<Artifact>,
  publish: (state: ArtifactPreviewState) => void,
) {
  let generation = 0;
  return {
    invalidate() {
      generation++;
    },
    async select(id: string) {
      const request = ++generation;
      if (!id) {
        publish({ status: "idle", id: "" });
        return;
      }
      publish({ status: "loading", id });
      try {
        const artifact = await fetchArtifact(id);
        if (request !== generation) return;
        if (!artifact || artifact.id !== id)
          throw new Error(
            "The server returned a different artifact. Select it again to retry.",
          );
        publish({ status: "ready", id, artifact });
      } catch (error) {
        if (request === generation)
          publish({
            status: "error",
            id,
            error:
              error instanceof Error
                ? error.message
                : "Artifact contents could not be loaded.",
          });
      }
    },
  };
}

export function artifactContent(artifact?: Artifact) {
  if (typeof artifact?.after !== "string") return { kind: "none" } as const;
  // Older run records stored empty strings even for screenshot, checkpoint,
  // and journal artifacts with no captured text.
  if (!artifact.before && artifact.after === "" && artifact.size > 0)
    return { kind: "none" } as const;
  if (typeof artifact.before === "string")
    return {
      kind: "diff",
      before: artifact.before,
      after: artifact.after,
    } as const;
  return { kind: "text", after: artifact.after } as const;
}

export function artifactMarkdown(artifact?: Artifact) {
  const content = artifactContent(artifact);
  const type = artifact?.mediaType?.split(";")[0];
  if (
    content.kind !== "none" &&
    (type === "text/markdown" ||
      (type === "text/plain" && /\.(md|markdown)$/i.test(artifact?.name || "")))
  )
    return content.after;
}

export function artifactVersions(artifact: Artifact, artifacts: Artifact[]) {
  const rootId = artifact.rootArtifactId || artifact.id;
  return artifacts
    .filter(
      (version) =>
        version.workspaceId === artifact.workspaceId &&
        (version.rootArtifactId || version.id) === rootId,
    )
    .sort((a, b) => a.createdAt.localeCompare(b.createdAt));
}

export function artifactVersionLabel(artifact: Artifact) {
  return artifact.parentArtifactId
    ? `Revision · ${new Date(artifact.createdAt).toLocaleString()}`
    : "Original";
}

export function artifactsForConversation(
  artifacts: Artifact[],
  runs: Run[],
  workspaceId: string,
  sessionId: string,
): Artifact[] {
  if (!workspaceId || !sessionId) return [];
  const runIds = new Set(
    runs
      .filter(
        (run) => run.workspaceId === workspaceId && run.sessionId === sessionId,
      )
      .map((run) => run.id),
  );
  return artifacts
    .filter(
      (artifact) =>
        artifact.workspaceId === workspaceId &&
        (!artifact.sessionId || artifact.sessionId === sessionId) &&
        (artifact.runId
          ? runIds.has(artifact.runId)
          : artifact.sessionId === sessionId),
    )
    .sort((a, b) => b.createdAt.localeCompare(a.createdAt));
}
