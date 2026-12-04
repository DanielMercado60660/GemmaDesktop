import { useEffect, useId, useState, type KeyboardEvent } from "react";
import { ArrowUpRight, Check, Cpu, LockKeyhole, Search } from "lucide-react";
import { Button, Modal } from "./ui";
import "./ChatModelPicker.css";

export type ChatModelChoice = {
  name: string;
  detail?: string;
  unavailableReason?: string;
};

type PickerOptions = {
  selectedModel: string;
  defaultModel: string;
  defaultUnavailableReason?: string;
  models: ChatModelChoice[];
  onSelect: (model: string) => void;
};

function ModelOptions({
  selectedModel,
  defaultModel,
  defaultUnavailableReason,
  models,
  onSelect,
}: PickerOptions) {
  const listId = useId();
  const [query, setQuery] = useState("");
  const [highlightedModel, setHighlightedModel] = useState<string | undefined>(
    selectedModel,
  );
  const defaultChoice = models.find((model) => model.name === defaultModel);
  const terms = query.trim().toLowerCase().split(/\s+/);
  const options = [
    {
      name: "",
      label: "Use default model",
      detail: defaultModel,
      unavailableReason:
        defaultUnavailableReason ?? defaultChoice?.unavailableReason,
      disabled: false,
      searchableText: "Use default model",
    },
    ...models.map((model) => ({
      ...model,
      label: model.name,
      disabled: Boolean(model.unavailableReason),
      searchableText: `${model.name} ${model.detail ?? ""}`,
    })),
  ]
    .map((option, index) => ({ ...option, id: `${listId}-${index}` }))
    .filter((option) => {
      const searchableText = option.searchableText.toLowerCase();
      return terms.every((term) => searchableText.includes(term));
    });
  const available = options.filter((option) => !option.disabled);
  const active =
    available.find((option) => option.name === highlightedModel) ??
    available[0];
  const activeId = active?.id;

  useEffect(() => {
    if (activeId) {
      document.getElementById(activeId)?.scrollIntoView?.({ block: "nearest" });
    }
  }, [activeId]);

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing || !active) return;
    switch (event.key) {
      case "ArrowDown":
      case "ArrowUp": {
        event.preventDefault();
        event.stopPropagation();
        const index = available.indexOf(active);
        const step = event.key === "ArrowDown" ? 1 : -1;
        setHighlightedModel(
          available[(index + step + available.length) % available.length].name,
        );
        break;
      }
      case "Enter":
        event.preventDefault();
        event.stopPropagation();
        onSelect(active.name);
        break;
    }
  }

  return (
    <>
      <label className="chat-model-search">
        <Search size={17} aria-hidden="true" />
        <input
          autoFocus
          role="combobox"
          aria-label="Search models"
          aria-controls={listId}
          aria-expanded="true"
          aria-autocomplete="list"
          aria-activedescendant={activeId}
          autoComplete="off"
          spellCheck={false}
          placeholder="Search models…"
          value={query}
          onKeyDown={handleKeyDown}
          onChange={(event) => {
            setQuery(event.target.value);
            setHighlightedModel(undefined);
          }}
        />
      </label>
      <ul
        className="chat-model-options"
        id={listId}
        role="listbox"
        aria-label="Chat models"
      >
        {options.map((option) => {
          const selected = option.name === selectedModel;
          return (
            <li
              id={option.id}
              key={option.name}
              role="option"
              aria-labelledby={`${option.id}-label`}
              aria-describedby={`${option.id}-detail`}
              aria-selected={selected}
              aria-disabled={option.disabled || undefined}
              data-active={option.id === activeId}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => {
                if (!option.disabled) onSelect(option.name);
              }}
            >
              <Cpu size={17} aria-hidden="true" />
              <span className="chat-model-option-copy">
                <strong id={`${option.id}-label`}>{option.label}</strong>
                <span id={`${option.id}-detail`}>
                  {option.detail && <span>{option.detail}</span>}
                  {option.unavailableReason && (
                    <span>{option.unavailableReason}</span>
                  )}
                </span>
              </span>
              {selected && <Check size={17} aria-hidden="true" />}
            </li>
          );
        })}
      </ul>
      {!options.length && (
        <p className="chat-model-empty" role="status">
          No models match your search.
        </p>
      )}
    </>
  );
}

export default function ChatModelPicker({
  open,
  onOpenChange,
  runtimeLabel,
  selectedModel,
  defaultModel,
  defaultUnavailableReason,
  models,
  onSelect,
  onManageModels,
  lockedReason,
  onCloseAutoFocus,
}: PickerOptions & {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  runtimeLabel: string;
  onManageModels: () => void;
  lockedReason?: string;
  onCloseAutoFocus?: (event: Event) => void;
}) {
  return (
    <Modal
      open={open}
      title="Choose chat model"
      description={`Models available through ${runtimeLabel}.`}
      onClose={() => onOpenChange(false)}
      onCloseAutoFocus={onCloseAutoFocus}
    >
      {lockedReason ? (
        <div className="chat-model-locked">
          <LockKeyhole size={18} aria-hidden="true" />
          <div>
            <strong>{selectedModel || defaultModel}</strong>
            <p>{lockedReason}</p>
          </div>
        </div>
      ) : (
        open && (
          <ModelOptions
            selectedModel={selectedModel}
            defaultModel={defaultModel}
            defaultUnavailableReason={defaultUnavailableReason}
            models={models}
            onSelect={(model) => {
              onSelect(model);
              onOpenChange(false);
            }}
          />
        )
      )}
      <div className="chat-model-footer">
        <Button size="small" variant="ghost" onClick={onManageModels}>
          Manage models
          <ArrowUpRight size={14} aria-hidden="true" />
        </Button>
      </div>
    </Modal>
  );
}
