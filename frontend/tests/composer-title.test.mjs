import test from "node:test";
import assert from "node:assert/strict";
import { createComposerStore, submitDraft } from "../src/lib/composer.ts";

async function titleFor(text) {
  const store = createComposerStore({ workspaceId: "w", sessionId: "" });
  store.update({ text });
  const submission = store.begin();
  let title;
  try {
    await submitDraft(store, submission, {
      async createSession(input) {
        title = input.title;
        return { id: "created" };
      },
      async startRun() {
        return {};
      },
    });
  } finally {
    store.finish(submission);
  }
  return title;
}

test("a new conversation title never ends in half of a surrogate pair", async () => {
  // The emoji occupies UTF-16 units 69 and 70, straddling the 70-unit limit.
  // A lone high surrogate is stored by the host as U+FFFD.
  const title = await titleFor(`${"a".repeat(69)}😀 and the rest of the prompt`);
  assert.doesNotMatch(title, /[\uD800-\uDBFF]$/);
  assert.equal(title, "a".repeat(69));
});

test("a new conversation title keeps a whole pair that fits the limit", async () => {
  assert.equal(
    await titleFor(`${"a".repeat(68)}😀 and the rest of the prompt`),
    `${"a".repeat(68)}😀`,
  );
  assert.equal(await titleFor("short prompt"), "short prompt");
});
