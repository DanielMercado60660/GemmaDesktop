import { useEffect, useState } from "react";
import { BookOpen } from "lucide-react";
import { api } from "../bridge";
import { Button, Modal } from "./ui";

export type TurnSkill = {
  id: string;
  name: string;
  description: string;
  digest: string;
};

export default function TurnSkillPicker({
  workspaceId,
  agentId,
  value,
  disabled,
  onChange,
}: {
  workspaceId: string;
  agentId: string;
  value?: TurnSkill;
  disabled?: boolean;
  onChange: (skill?: TurnSkill) => void;
}) {
  const [open, setOpen] = useState(false);
  const [options, setOptions] = useState<{
    items: TurnSkill[];
    reason?: string;
  }>();
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    let current = true;
    setOptions(undefined);
    setError("");
    void api<{ items: TurnSkill[]; reason?: string }>("skill.choices", {
      workspaceId,
      agentId,
    }).then(
      (result) => {
        if (current) setOptions(result);
      },
      (err: unknown) => {
        if (current) setError(err instanceof Error ? err.message : String(err));
      },
    );
    return () => {
      current = false;
    };
  }, [agentId, open, workspaceId]);

  return (
    <>
      <Button
        size={value ? "small" : "icon"}
        variant={value ? "secondary" : "ghost"}
        aria-label={
          value
            ? `Next turn skill: ${value.name}`
            : "Choose a skill for the next turn"
        }
        title={
          value
            ? `${value.name} · ${value.digest.slice(0, 12)}`
            : "Choose a skill for the next turn"
        }
        onClick={() => setOpen(true)}
        disabled={disabled}
      >
        <BookOpen size={16} aria-hidden="true" />
        {value && <span className="sr-only">{value.name}</span>}
      </Button>
      <Modal
        open={open}
        onClose={() => setOpen(false)}
        title="Choose a skill for the next turn"
        description="Gemma uses the selected version for this turn. The skill has the same tools and permissions as the agent."
      >
        {error && (
          <p role="alert" className="error-text">
            {error}
          </p>
        )}
        {!error && !options && <p role="status">Loading permitted skills…</p>}
        {options && !options.items.length && (
          <p>
            {options.reason ||
              "Add an imported skill to this agent’s capability profile."}
          </p>
        )}
        {options?.items.map((skill) => (
          <div className="connection-main" key={skill.id}>
            <div className="flex-1">
              <strong>{skill.name}</strong>{" "}
              <small className="mono">{skill.digest.slice(0, 12)}</small>
              <p>{skill.description}</p>
            </div>
            <Button
              onClick={() => {
                onChange(skill);
                setOpen(false);
              }}
            >
              Use next turn
            </Button>
          </div>
        ))}
        <div className="modal-actions">
          {value && (
            <Button
              onClick={() => {
                onChange();
                setOpen(false);
              }}
            >
              Clear skill
            </Button>
          )}
          <Button onClick={() => setOpen(false)}>Close</Button>
        </div>
      </Modal>
    </>
  );
}
