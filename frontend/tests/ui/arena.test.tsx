import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { api } from "../../src/bridge";
import ArenaPanel from "../../src/components/ArenaPanel";
import { ConfirmationProvider } from "../../src/components/Confirmation";
import type { State } from "../../src/types";

vi.mock("../../src/bridge", () => ({ api: vi.fn() }));

it("requires explicit confirmation before publishing the selected previewed patch", async () => {
  const baseline = {
    key: "baseline",
    agentName: "Baseline",
    model: "Gemma",
    status: "completed",
    patch: "+baseline",
    patchDigest: "baseline-digest",
  };
  const candidate = {
    key: "candidate",
    agentName: "Candidate",
    model: "Gemma",
    status: "completed",
    patch: "+candidate",
    patchDigest: "candidate-digest",
    verification: { verificationPassed: true, exitCode: 0 },
  };
  let record = {
    id: "trial",
    status: "completed",
    prompt: "Update the sample",
    results: [baseline, candidate],
    publication: undefined as { status: string; arm: string } | undefined,
  };
  vi.mocked(api).mockImplementation(async (method) => {
    if (method === "arena.list") return [record];
    if (method === "arena.get") return record;
    if (method === "arena.apply") {
      record = {
        ...record,
        publication: { status: "committed", arm: "candidate" },
      };
      return record;
    }
    throw new Error(`Unexpected request ${method}`);
  });
  const state = { agents: [], settings: {} } as unknown as State;
  render(
    <ConfirmationProvider>
      <ArenaPanel
        state={state}
        action={async () => undefined}
        workspaceId="workspace"
        sessionId=""
        refreshKey={0}
      />
    </ConfirmationProvider>,
  );
  const user = userEvent.setup();
  expect(await screen.findByText("+baseline")).toBeTruthy();
  expect(screen.getByText("+candidate")).toBeTruthy();
  expect(screen.getByText("Check passed")).toBeTruthy();

  await user.click(
    screen.getByRole("button", { name: "Apply candidate patch" }),
  );
  let dialog = screen.getByRole("alertdialog", {
    name: "Apply Candidate's patch?",
  });
  await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
  expect(api).not.toHaveBeenCalledWith("arena.apply", expect.anything());

  await user.click(
    screen.getByRole("button", { name: "Apply candidate patch" }),
  );
  dialog = screen.getByRole("alertdialog", {
    name: "Apply Candidate's patch?",
  });
  await user.click(within(dialog).getByRole("button", { name: "Apply patch" }));
  expect(await screen.findByText("Applied the candidate patch.")).toBeTruthy();
  expect(api).toHaveBeenCalledWith("arena.apply", {
    workspaceId: "workspace",
    id: "trial",
    arm: "candidate",
    patchDigest: "candidate-digest",
  });
  expect(
    screen.queryByRole("button", { name: "Apply baseline patch" }),
  ).toBeNull();
});
