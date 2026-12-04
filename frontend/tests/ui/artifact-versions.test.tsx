import { useRef, useState } from "react";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { api } from "../../src/bridge";
import ArtifactPreviewDialog from "../../src/components/ArtifactPreviewDialog";
import type { Action } from "../../src/management/shared";
import type { Artifact } from "../../src/types";

vi.mock("../../src/bridge", () => ({ api: vi.fn(), openExternal: vi.fn() }));
vi.mock("../../src/components/CodeEditor", () => ({
  default: ({ value, original }: { value: string; original?: string }) => (
    <div aria-label="Comparison">
      <pre>{original}</pre>
      <pre>{value}</pre>
    </div>
  ),
}));

it("exports the selected snapshot, creates a revision, and reopens the original", async () => {
  const first: Artifact = {
    id: "original",
    name: "Implementation.md",
    workspaceId: "workspace",
    sessionId: "chat",
    mediaType: "text/markdown",
    createdAt: "2026-12-03T19:00:00Z",
    size: 16,
    after: "# Original plan\n",
  };
  const second: Artifact = {
    ...first,
    id: "revised",
    rootArtifactId: first.id,
    parentArtifactId: first.id,
    createdAt: "2026-12-03T19:01:00Z",
    after: "# Revised plan\n",
  };
  vi.mocked(api).mockImplementation(async (method, params) => {
    const id = (params as { id: string }).id;
    if (method === "artifact.get") return id === second.id ? second : first;
    if (method === "artifact.export") return { path: `/tmp/${first.name}` };
    throw new Error(`Unexpected request ${method}`);
  });
  const save = vi.fn<(method: string, params: unknown) => Promise<Artifact>>(
    async () => second,
  );
  function Preview() {
    const [records, setRecords] = useState([first]);
    const [selected, setSelected] = useState(first.id);
    const trigger = useRef<HTMLButtonElement>(null);
    const action: Action = async <T,>(method: string, params: unknown) => {
      const next = await save(method, params);
      setRecords([first, next]);
      return next as T;
    };
    return (
      <ArtifactPreviewDialog
        artifact={records.find((record) => record.id === selected)}
        artifacts={records}
        action={action}
        theme="dark"
        onClose={() => setSelected("")}
        onSelect={setSelected}
        triggerRef={trigger}
      />
    );
  }
  render(<Preview />);
  const user = userEvent.setup();
  const preview = await screen.findByRole("dialog", { name: first.name });
  await within(preview).findByRole("heading", { name: "Original plan" });
  await user.click(within(preview).getByRole("button", { name: "Save As…" }));
  await within(preview).findByText("Saved to /tmp/Implementation.md");
  expect(api).toHaveBeenCalledWith("artifact.export", { id: first.id });

  await user.click(
    within(preview).getByRole("button", { name: "Create revision" }),
  );
  const editor = within(preview).getByRole("textbox", {
    name: "Revision Markdown",
  });
  expect((editor as HTMLTextAreaElement).value).toBe(first.after);
  await user.clear(editor);
  await user.type(editor, second.after!);
  await user.click(
    within(preview).getByRole("button", { name: "Save revision" }),
  );
  expect(save).toHaveBeenCalledWith("artifact.revise", {
    id: first.id,
    content: second.after,
  });
  const comparison = await within(preview).findByLabelText("Comparison");
  expect(comparison.textContent).toContain("# Original plan");
  expect(comparison.textContent).toContain("# Revised plan");

  await user.selectOptions(
    within(preview).getByRole("combobox", { name: "Version" }),
    first.id,
  );
  await within(preview).findByRole("heading", { name: "Original plan" });
  expect(within(preview).queryByLabelText("Comparison")).toBeNull();
});
