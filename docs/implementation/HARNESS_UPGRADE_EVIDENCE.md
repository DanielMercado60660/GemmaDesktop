# Harness upgrade live checks

Checks used the installed Ollama Gemma 26B model with disposable workspaces and synthetic input. The measurements describe these samples.

## Native Mac and artifacts

The Ollama-only build was signed under a separate QA bundle identity and run with a temporary app profile. A native chat generated a release plan using `gemma4:26b-mlx`. The saved Markdown reopened after quitting and relaunching the app. An artifact-only 26B review saved a separate Markdown result in 6.7 seconds of generation, with 221 prompt tokens and 329 output tokens reported by Ollama. Closing the review returned keyboard focus to the composer.

The native Save As dialog exported the original 442-byte Markdown snapshot exactly. In the same preview, a new revision opened with the original selected for comparison. The Mac app automatically opened a new branch containing the completed turn and an empty execution history. A previous native check saved a workspace-scoped fact. With a separate loopback fixture, the signed build showed a review error after the dialog had been closed. Automated checks cover reduced motion, version persistence, and independent branch history.

In the production build served to a browser with an isolated profile, **Stop review** disconnected an active Ollama `gemma4:26b-mlx` stream within 133 ms of the click. The stopped review saved no artifact and kept its input. Retrying from the same dialog acquired the model slot and saved one completed review.

Memory can recall approved workspace and user facts when enabled for a workspace. Before compaction, explicit requests such as “Remember that …” can produce suggestions that retain the source message ID. Suggestions require approval before recall and dismissed sources stay dismissed. Workspace restore uses recorded text edits, creations, and deletions that have verified before-images. It previews conflicts and exclusions before applying and keeps a recovery receipt if interrupted.

## Arena and MCP

Paired Arena fixtures checked independent worktrees, patch checks, cancellation, and restart recovery. In the live one-arm smoke test, Gemma 26B changed `status.txt` from `draft` to `ready` and passed the frozen read-only check in 5.8 seconds. The source workspace stayed clean and the trial worktree was removed. [Writable Arena guide](WRITABLE_ARENA.md)

An isolated Codex CLI configuration discovered and called both MCP stdio transforms. The shared-runtime process test verified separate client identities, owner-only approval access, exclusive ownership of the app profile, and access after restart. [MCP and shared runtime guide](MCP_SHARED_RUNTIME.md)

## One-turn skill and focused tools

The model read a synthetic readiness code and added the marker specified by a selected skill. Both arms used `gemma4:26b-mlx`, a 4,096-token context, temperature 0, and a 256-token output limit.

| Initial tools | Correct | Tool declaration bytes | Tool calls | Tool failures | Prompt tokens | Wall time |
|---|---:|---:|---:|---:|---:|---:|
| All permitted tools | Yes | 4,340 | 1 | 0 | 3,561 | 3.5 s |
| Inspection tools | Yes | 2,971 | 2 | 0 | 4,602 | 3.8 s |

The focused profile cut declaration bytes by 32% and made one additional tool call. Its wall time and total prompt tokens rose in this pair. Ollama reported roughly 2.54 s and 2.38 s of prompt evaluation, respectively. The receipts did not include cached-token counts.

The deterministic skill test checks matching system text and tool declarations before and after activation. It also checks that the selected skill body appears in a user message for one turn and that unrequested resources stay out of the prompt.

```sh
GEMMA_LIVE_HARNESS_MODEL=gemma4:26b-mlx go test ./internal/app -run '^TestLiveTurnSkillFocusedToolProfile$' -count=1 -v
```

## Bounded data batch

Two synthetic CSV files contained six rows. The task asked for raw JSON with the count and total cents of paid rows. The answer was four rows and 2,750 cents. One arm used the current `read_file` tool and let Gemma compute the answer. The second exposed one bounded operation that called the same reader for both paths, filtered by status, and returned the count and sum.

Both arms used `gemma4:26b-mlx` on Ollama 0.40.19 with thinking off, a 4,096-token context, temperature 0, and a 256-token output limit. The model digest was `sha256:f0fc7e0ae4947d382989b1f57db3d098a86b87c5b6e9523b9561ba81a2a64879`.

| Arm | Correct values | Raw JSON contract | Model rounds | Tool calls | Tool failures | Prompt tokens | Output tokens | Wall time |
|---|---|---|---:|---:|---:|---:|---:|---:|
| Existing reader | Yes | Failed | 2 | 2 | 0 | 723 | 64 | 1.9 s |
| Structured batch | Yes | Failed | 2 | 1 | 0 | 502 | 63 | 1.6 s |

Both replies contained the correct values in a Markdown code fence. The strict grader rejected both for that format. The batch saved one tool call and 221 prompt tokens. Each arm took two actual provider generation calls. A generic execution tool would need evidence of a task that focused tools and bounded operations cannot handle.

```sh
GEMMA_LIVE_BATCH_MODEL=gemma4:26b-mlx go test ./internal/engine -run '^TestLiveBoundedDataBatch$' -count=1 -v
```

## Ordinary coding and task verification

The ordinary chat path ran two existing development fixtures in disposable app profiles and workspaces. Both used Ollama `gemma4:26b-mlx`, a 16,384-token context, thinking off, temperature 0, and a 1,536-token output limit. Independent checker controls rejected the untouched fixtures and accepted the reference repairs. Approvals were scoped to the fixture changes and the declared test command.

| Fixture | Tool calls | Wall time | Run and host verification | Independent checks |
|---|---:|---:|---|---:|
| Billing crash from a traceback, first attempt | 15 | 90.7 s | Deadline exceeded, unverified | 7/7 |
| Billing crash from a traceback, corrected approval | 16 | 90.8 s | Deadline exceeded, unverified | 4/7 |
| Calculator repair | 10 | 39.5 s | Completed, check passed | 3/3 |

The first billing attempt fixed the code and added a regression test that failed on the original implementation. The test driver incorrectly denied the frozen read-only verification call. With that rule corrected, the second attempt wrote a regression test and exhausted its budget while trying alternative test commands. The calculator control reproduced the failure, edited the implementation, and passed the app's declared check. All three runs preserved protected inputs. The billing fixture used the local synthetic traceback under `workspace/logs/nightly.log`, which the repository's log ignore rule excludes.
