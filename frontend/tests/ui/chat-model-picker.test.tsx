import { useRef, useState, type ComponentProps } from "react";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import ChatModelPicker from "../../src/components/ChatModelPicker";

function show(overrides: Partial<ComponentProps<typeof ChatModelPicker>> = {}) {
  const onSelect = vi.fn();
  const onManageModels = vi.fn();

  function Harness() {
    const [open, setOpen] = useState(false);
    const trigger = useRef<HTMLButtonElement>(null);
    return (
      <>
        <button ref={trigger} onClick={() => setOpen(true)}>
          Current chat model
        </button>
        <ChatModelPicker
          open={open}
          onOpenChange={setOpen}
          runtimeLabel="Ollama"
          selectedModel="gemma4:26b"
          defaultModel="gemma4:e4b"
          models={[
            { name: "gemma4:e4b" },
            {
              name: "gemma4:12b",
              unavailableReason: "Install this model in Ollama first.",
            },
            { name: "gemma4:26b", detail: "57 GB" },
          ]}
          onSelect={onSelect}
          onManageModels={onManageModels}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            trigger.current?.focus();
          }}
          {...overrides}
        />
      </>
    );
  }

  render(<Harness />);
  return {
    user: userEvent.setup(),
    trigger: screen.getByRole("button", { name: "Current chat model" }),
    onSelect,
    onManageModels,
  };
}

it("selects a filtered model with the keyboard and skips unavailable results", async () => {
  const { user, trigger, onSelect } = show();
  await user.click(trigger);
  const picker = screen.getByRole("dialog", { name: "Choose chat model" });
  expect(picker.textContent).toContain("Ollama");

  const search = within(picker).getByRole("combobox", {
    name: "Search models",
  });
  await waitFor(() => expect(document.activeElement).toBe(search));
  await user.type(search, "12b");
  const unavailable = within(picker).getByRole("option", {
    name: "gemma4:12b",
  });
  expect(unavailable.getAttribute("aria-disabled")).toBe("true");
  expect(unavailable.textContent).toContain(
    "Install this model in Ollama first.",
  );
  await user.keyboard("{Enter}");
  await user.click(unavailable);
  expect(onSelect).not.toHaveBeenCalled();
  expect(document.activeElement).toBe(search);

  await user.clear(search);
  await user.type(search, "GEMMA4:");
  await user.keyboard("{ArrowDown}");
  const target = within(picker).getByRole("option", { name: "gemma4:26b" });
  expect(search.getAttribute("aria-activedescendant")).toBe(target.id);
  await user.keyboard("{Enter}");

  expect(onSelect).toHaveBeenCalledExactlyOnceWith("gemma4:26b");
  expect(screen.queryByRole("dialog")).toBeNull();
  await waitFor(() => expect(document.activeElement).toBe(trigger));
});

it("matches a model by name and detail", async () => {
  const { user, trigger } = show();
  await user.click(trigger);
  await user.type(screen.getByRole("combobox"), "gemma4 57 gb");

  const options = screen.getAllByRole("option");
  expect(options).toHaveLength(1);
  expect(options[0]).toBe(screen.getByRole("option", { name: "gemma4:26b" }));
});

it("clears its search after Escape and allows restoring an unavailable default model", async () => {
  const { user, trigger, onSelect } = show({
    models: [
      {
        name: "gemma4:e4b",
        unavailableReason: "Install the default model in Ollama first.",
      },
      { name: "gemma4:26b" },
    ],
  });
  await user.click(trigger);
  await user.type(screen.getByRole("combobox"), "missing");
  expect(screen.getByRole("status").textContent).toBe(
    "No models match your search.",
  );
  await user.keyboard("{Escape}");
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(onSelect).not.toHaveBeenCalled();

  await user.click(trigger);
  expect((screen.getByRole("combobox") as HTMLInputElement).value).toBe("");
  const defaultChoice = screen.getByRole("option", {
    name: "Use default model",
  });
  expect(defaultChoice.textContent).toContain("gemma4:e4b");
  expect(defaultChoice.textContent).toContain(
    "Install the default model in Ollama first.",
  );
  expect(defaultChoice.hasAttribute("aria-disabled")).toBe(false);
  expect(
    screen
      .getByRole("option", { name: "gemma4:e4b" })
      .getAttribute("aria-disabled"),
  ).toBe("true");
  await user.click(defaultChoice);
  expect(onSelect).toHaveBeenCalledExactlyOnceWith("");
});

it("shows which model is locked and offers model management without allowing a switch", async () => {
  const { user, trigger, onSelect, onManageModels } = show({
    runtimeLabel: "Managed MLX",
    lockedReason: "The workspace qualification requires this model.",
  });
  await user.click(trigger);
  const picker = screen.getByRole("dialog", { name: "Choose chat model" });
  expect(picker.textContent).toContain("gemma4:26b");
  expect(picker.textContent).toContain(
    "The workspace qualification requires this model.",
  );
  expect(within(picker).queryByRole("combobox")).toBeNull();
  await user.click(
    within(picker).getByRole("button", { name: "Manage models" }),
  );
  expect(onManageModels).toHaveBeenCalledTimes(1);
  expect(onSelect).not.toHaveBeenCalled();
});
