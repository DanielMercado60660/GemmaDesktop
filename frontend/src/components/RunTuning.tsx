import { useState } from "react";
import { FlaskConical } from "lucide-react";
import type { Run } from "../types";
import type { Action } from "../management/shared";
import { Button, Field, Modal } from "./ui";

type Baseline = {
  id: string;
  name: string;
  provenance: string;
  spec: { workspaceId: string; agentId: string };
};
type Proposal = {
  id: string;
  before: string;
  tuningGuidance: string;
  tuningStatus: "staged" | "candidate" | "rejected";
  candidateArmId?: string;
};

export default function RunTuning({
  run,
  action,
}: {
  run: Run;
  action: Action;
}) {
  const [proposal, setProposal] = useState<Proposal>();
  const [choices, setChoices] = useState<Baseline[]>([]);
  const [baseline, setBaseline] = useState("");
  const [busy, setBusy] = useState(false);

  async function open() {
    setBusy(true);
    try {
      const next = await action<Proposal>("harness.tuning.propose", {
        runId: run.id,
      });
      if (!next) return;
      setProposal(next);
      if (next.tuningStatus !== "staged") return;
      const response = await action<{ items: Baseline[] }>("harness.arms.list");
      setChoices(
        (response?.items || []).filter(
          (item) =>
            item.provenance === "product:frozen" &&
            item.spec.workspaceId === run.workspaceId &&
            item.spec.agentId === (run.agentId || "default"),
        ),
      );
    } finally {
      setBusy(false);
    }
  }

  async function reject() {
    if (!proposal) return;
    setBusy(true);
    try {
      const rejected = await action<Proposal>("harness.tuning.reject", {
        artifactId: proposal.id,
      });
      if (rejected) setProposal(rejected);
    } finally {
      setBusy(false);
    }
  }

  async function stage() {
    if (!proposal || !baseline) return;
    setBusy(true);
    try {
      const staged = await action<Proposal>("harness.tuning.stage", {
        artifactId: proposal.id,
        baselineArmId: baseline,
      });
      if (staged) setProposal(staged);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <Button
        size="small"
        variant="ghost"
        onClick={open}
        loading={busy && !proposal}
      >
        <FlaskConical size={14} />
        Draft tuning proposal
      </Button>
      <Modal
        open={!!proposal}
        onClose={() => setProposal(undefined)}
        title="Tune a failed run"
        description="A copy of the proposed guidance is saved in this conversation’s artifacts."
      >
        {proposal && (
          <div className="form-stack">
            <p>{proposal.before.replace(/^# Run evidence\s*/, "")}</p>
            <div className="panel">
              <h3>Proposed tool guidance</h3>
              <p style={{ whiteSpace: "pre-line" }}>
                {proposal.tuningGuidance}
              </p>
            </div>
            {proposal.tuningStatus === "rejected" ? (
              <p role="status">Proposal rejected.</p>
            ) : proposal.candidateArmId ? (
              <p role="status">
                Candidate staged in Harness Lab. Qualification and independent
                review are required for activation.
              </p>
            ) : choices.length > 0 ? (
              <Field label="Frozen product baseline">
                <select
                  value={baseline}
                  onChange={(e) => setBaseline(e.target.value)}
                  disabled={busy}
                >
                  <option value="">Choose a baseline</option>
                  {choices.map((item) => (
                    <option key={item.id} value={item.id}>
                      {item.name}
                    </option>
                  ))}
                </select>
              </Field>
            ) : (
              !busy && (
                <p>
                  Freeze the current workspace and agent in Harness Lab to stage
                  this candidate.
                </p>
              )
            )}
            <div className="modal-actions">
              <Button onClick={() => setProposal(undefined)}>Close</Button>
              {proposal.tuningStatus === "staged" && (
                <Button onClick={reject} disabled={busy}>
                  Reject proposal
                </Button>
              )}
              {proposal.tuningStatus === "staged" && choices.length > 0 && (
                <Button
                  variant="default"
                  onClick={stage}
                  disabled={!baseline}
                  loading={busy}
                >
                  Stage candidate
                </Button>
              )}
            </div>
          </div>
        )}
      </Modal>
    </>
  );
}
