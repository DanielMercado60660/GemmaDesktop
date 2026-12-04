# GemmaDesktop MCP and shared runtime

## MCP over stdio

Run the packaged `gemma-desktop` executable with `-mcp-stdio`. This mode serves two read-only tools over the Model Context Protocol. It opens no GemmaDesktop data directory and makes no model request.

| Tool | Input | Result |
| --- | --- | --- |
| `text_metrics` | `text`, UTF-8 up to 64 KiB | Bytes, Unicode characters, whitespace-delimited words, and lines. |
| `format_json` | `json`, one JSON value up to 64 KiB | Indented JSON preserving key order, repeated keys, and numeric spellings. |

A local Codex CLI MCP configuration can launch the executable directly.

```toml
[mcp_servers.gemmadesktop]
command = "/absolute/path/to/gemma-desktop"
args = ["-mcp-stdio"]
```

## Authenticated shared runtime

Create credentials in a private directory. The command creates the file with one owner and one client, each with its own bearer token. It preserves an existing file.

```sh
gemma-desktop -shared-init-credentials /private/path/credentials.json
gemma-desktop -shared-runtime 127.0.0.1:8790 \
  -shared-credentials /private/path/credentials.json
```

The listener starts alongside the desktop when the flags are present. Add `-shared-headless` for a standalone runtime. The desktop and listener share one Core and inference admission gate. `-data-dir` selects the application data directory. Its existing lock permits one Core at a time.

Copy only the named client token to a client that sends reviews. Keep the owner token with the user who answers approvals. The credentials file can register up to 32 distinct identities with exactly one owner. Restart the runtime after updating those entries.

Send `Authorization: Bearer <token>` on each request and `Content-Type: application/json` on POST requests. Use the exact loopback address printed at startup.

| Method and path | Identity | Contract |
| --- | --- | --- |
| `GET /v1/status` | Registered client or owner | Returns the caller identity and local Ollama availability. |
| `POST /v1/review` | Registered client or owner | Takes `{"text":"sample text"}`. Performs one bounded local review using the default agent's model and returns the result to that caller. The request contains the supplied text and the fixed review rubric. |
| `GET /v1/approvals` | Owner | Returns up to 100 active approval intents from the shared Core. |
| `POST /v1/approvals` | Owner | Takes `{"id":"approval-id","allow":false}`. Records a decision for one pending intent, including the authenticated owner identity. |

Approval receipts remain available after restart. Pending actions still follow the app's normal recovery lifecycle. The developer HTTP listener and shared runtime run in separate modes.
