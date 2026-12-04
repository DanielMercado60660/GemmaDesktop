import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test, vi } from "vitest";
import { api } from "../../src/bridge";
import { ConfirmationProvider } from "../../src/components/Confirmation";
import WorkspaceRestore from "../../src/components/WorkspaceRestore";

vi.mock("../../src/bridge", () => ({ api: vi.fn() }));

test("shows an excluded restore effect with no verified paths", async () => {
  vi.mocked(api).mockResolvedValueOnce({
    revision: "reviewed",
    files: [],
    unsupported: [
      { tool: "run", paths: null, reason: "A run has no verified start time." },
    ],
    canApply: false,
  });
  const user = userEvent.setup();
  render(
    <ConfirmationProvider>
      <WorkspaceRestore sessionId="branch" busy={false} />
    </ConfirmationProvider>,
  );

  await user.click(
    screen.getByRole("button", { name: "Preview workspace restore" }),
  );

  expect(await screen.findByText("Excluded effects (1)")).toBeTruthy();
  expect(screen.getByText(/A run has no verified start time/)).toBeTruthy();
  expect(
    screen.getByRole<HTMLButtonElement>("button", {
      name: "Review and restore",
    }).disabled,
  ).toBe(true);
});
