# Writable Arena

Open **Harness Lab**, then **Arena**. Select the root of a clean Git workspace, a writable Ollama baseline agent, and optionally a different candidate agent. Give each arm the same edit task. Add a check command to verify each result in a read-only sandbox.

Each arm receives the same bounded source snapshot in an app-owned detached Git worktree. The app freezes the selected agent controls and model identity. The model can use its permitted text tools inside its worktree. The host alone runs the optional check command. Private execution paths are excluded and unsupported source paths, such as Git submodules or symlinks in the snapshot, produce an admission error.

Read the patches, timings, tool receipts, and check results side by side. **Apply patch** confirms one completed arm. The host reconstructs the exact saved result, checks the original commit and full source snapshot, then publishes through the recoverable workspace change journal. A completed apply changes working files and leaves the user's Git index available for review and staging.

Worktrees are removed on completion and cancellation. Startup marks abandoned trials as interrupted and cleans their scratch data. If a confirmed patch interrupted publication, startup recovers the journal before that trial can publish again.
