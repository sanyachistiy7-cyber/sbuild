# S Build

A desktop app for coding with Grok.

Run `sbuild` in a project folder (or double-click `sbuild.exe`) and a window opens: pick a model, paste your xAI key and work with an agent that reads and edits your code and runs commands. There is also a terminal UI and a one-shot mode for scripts.

Under the hood it's a coding agent in Go: one binary, files and shell as tools, MCP servers, subagents in git worktrees, hooks, plugins and skills.

The default provider is [xAI](https://docs.x.ai). Point `base_url` at OpenAI, OpenRouter, Ollama, Groq, DeepSeek, LM Studio, vLLM or anything else that speaks `/v1/chat/completions`. Anthropic and Gemini are supported too.

Not a fork of Grok Build: same job, own code.

## Requirements

- Go 1.26+
- A model that supports OpenAI tool calling (local models vary)

## Install

With Go:

```powershell
go install github.com/sanyachistiy7-cyber/sbuild/cmd/sbuild@latest
```

Or from a clone:

```powershell
go build -o sbuild.exe ./cmd/sbuild
```

Double-click `sbuild.exe` or `start.bat` to open the desktop window. On Windows it runs in Edge or Chrome app mode, on macOS and Linux it opens in the default browser.

Terminal UI: `sbuild tui`. One-shot: `sbuild -p "..."`.

Put `sbuild.exe` on your PATH, or run it from the repo root.

## Quick start

1. Get an API key at [console.x.ai](https://console.x.ai).
2. Set it (never commit keys):

```powershell
$env:XAI_API_KEY = "xai-..."
```

3. Run in a project:

```powershell
sbuild
sbuild -p "summarize this repo"
sbuild -p --yolo "run tests and fix failures"
```

Headless `-p` prints the turn and exits. Without arguments you get the desktop window, where you pick the model and paste the API key.

```powershell
cd path\to\your\project
sbuild
sbuild setup
```

## Configuration

Layers, highest wins:

1. CLI flags (`-m`, `--yolo`, `--cwd`, `-p`)
2. Env (`XAI_API_KEY`, `SBUILD_MODEL`, `SBUILD_YOLO`, `SBUILD_HOME`)
3. Project `.sbuild/config.toml`
4. User `%USERPROFILE%\.sbuild\config.toml` (`~/.sbuild/config.toml`)
5. Built-in defaults

User config is created on first run if missing. Example:

```toml
[models]
default = "grok-4.5"

[model.grok-4.5]
model = "grok-4.5"
base_url = "https://api.x.ai/v1"
env_key = "XAI_API_KEY"
api_backend = "chat_completions"
context_window = 131072
name = "Grok 4.5"

[model.openai]
model = "gpt-4.1"
base_url = "https://api.openai.com/v1"
env_key = "OPENAI_API_KEY"
api_backend = "chat_completions"
name = "OpenAI"

[model.openrouter]
model = "anthropic/claude-sonnet-4"
base_url = "https://openrouter.ai/api/v1"
env_key = "OPENROUTER_API_KEY"
api_backend = "chat_completions"
name = "OpenRouter"

[model.ollama]
model = "qwen2.5-coder:32b"
base_url = "http://127.0.0.1:11434/v1"
api_key = "ollama"
api_backend = "chat_completions"
context_window = 32768
name = "Ollama"

[model.claude]
model = "claude-sonnet-4-5"
api_backend = "messages"
env_key = "ANTHROPIC_API_KEY"
name = "Claude"

[model.gemini]
model = "gemini-2.5-flash"
api_backend = "gemini"
env_key = ["GEMINI_API_KEY", "GOOGLE_API_KEY"]
name = "Gemini"

[ui]
theme = "night"   # night | day | tokyo | rosepine

[tools]
web_provider = "duckduckgo"   # duckduckgo | brave | off

# [mcp_servers.fs]
# command = "npx"
# args = ["-y", "@modelcontextprotocol/server-filesystem", "."]
#
# [mcp_servers.remote]
# url = "https://mcp.example.com/mcp"
# headers = { Authorization = "Bearer ${MCP_TOKEN}" }
```

`api_backend` values: `chat_completions` (default), `messages` (Anthropic), `gemini`.

Credential order per model: `api_key` in TOML → first non-empty `env_key` → `XAI_API_KEY` only for SpaceXAI models. Claude uses `ANTHROPIC_API_KEY` (`x-api-key`). Gemini uses `GEMINI_API_KEY` or `GOOGLE_API_KEY`. Brave search uses `BRAVE_API_KEY`.

## CLI

```
sbuild                         # desktop window in the current directory
sbuild tui                     # terminal UI
sbuild -p "prompt"             # one-shot, no TUI
sbuild -m ollama -p "hi"       # pick a configured model
sbuild --yolo -p "run tests"   # auto-approve edits and shell
sbuild --cwd D:\proj           # run against another tree
sbuild -c                      # continue last session for this cwd
sbuild --resume <id>           # resume a session
sbuild mcp list                # configured MCP servers
sbuild --sandbox workspace     # path gate; Linux uses bwrap if installed
sbuild --worktree feat-x       # run in a new git worktree (kept after exit)
sbuild plugin install ./my-plugin --trust
sbuild plugin list
sbuild agent --yolo stdio      # ACP for editors
sbuild agent --yolo serve --bind 127.0.0.1:2420
sbuild sessions                # recent sessions
sbuild setup                   # pick a model and paste an API key
sbuild version
```

## Slash commands (TUI)

`/new` `/resume` `/model` `/yolo` `/compact` `/theme` `/plan` `/memory` `/hooks` `/dashboard` `/help` `/session` `/context`

Skills with `SKILL.md` become `/name` when user-invocable.

## Tools

`read_file` `write_file` `search_replace` `list_dir` `grep` `run_terminal_command` `todo_write` `web_search` `web_fetch` `memory_search` `memory_write` `spawn_subagent` `enter_plan_mode` `exit_plan_mode` `ask_user_question`

MCP tools appear as `server__tool`. Read-only tools auto-allow. Edits and shell ask unless `--yolo`. “Always this action” is saved per project under `~\.sbuild\grants\`. Default shell on Windows is PowerShell.

### Plan mode

`/plan` or `enter_plan_mode`: only `*.plan.md` (the session plan file) can be edited. Write the plan, then `exit_plan_mode`.

### Memory

Markdown files under `~\.sbuild\memory\`. Toggle with `/memory on|off` or `[memory] enabled = false` / `SBUILD_MEMORY=0`.

### Subagents

`spawn_subagent` with `subagent_type` `general-purpose`, `explore` (no file edits), or `plan`. `isolation=worktree` makes a git worktree under `.sbuild/worktrees/` and removes it when the child finishes. `capability_mode` is `read-only` / `read-write` / `execute` / `all`. `background=true` returns an id; collect with `get_subagent_output`. Disable with `[subagents] enabled = false`.

Main session: `sbuild --worktree name` (the worktree is kept).

### Hooks

JSON files in `~\.sbuild\hooks\` and `.sbuild/hooks/`:

```json
{
  "hooks": {
    "PreToolUse": [{
      "matcher": "Bash|run_terminal_command",
      "hooks": [{ "type": "command", "command": "echo checking", "timeout": 5 }]
    }],
    "Stop": [{
      "hooks": [{ "type": "http", "url": "http://127.0.0.1:9/stop" }]
    }]
  }
}
```

`PreToolUse` can `{"decision":"deny","reason":"..."}` (or exit code 2). `Stop` can `{"decision":"block","reason":"run the tests"}`. Fail-open on crashes.

### Plugins

A plugin is a folder with `plugin.toml` plus optional `skills/` and `hooks/`.

```
sbuild plugin install ./my-plugin --trust
sbuild plugin marketplace add team https://github.com/org/plugins.git
```

Without `--trust` install is refused. Trusted plugins load skills and hooks.

### Sandbox

`--sandbox off|workspace|read-only|strict` or `[sandbox] profile = "workspace"`.

File tools are always gated in userspace. On **Linux**, if `bwrap` is on PATH, shell commands run inside bubblewrap (`workspace` = `/` read-only plus CWD/home/tmp writable; `read-only`/`strict` also `--unshare-net`). Without bwrap, `read-only`/`strict` block the shell tool. Windows has no kernel sandbox.

### Skills compatibility (opt-in)

```toml
[compat.claude]
skills = true

[compat.cursor]
skills = true
```

Or `SBUILD_CLAUDE_SKILLS=1` / `SBUILD_CURSOR_SKILLS=1`. Vendor default skills such as Cursor `shell` are skipped.

### ACP

`sbuild agent --yolo stdio` speaks JSON-RPC on stdin/stdout: `initialize`, `session/new`, `session/prompt`, `session/cancel`, `session/load`, `session/list`. Notifications: `session/update`. HTTP: `sbuild agent serve`.

## Layout

```
cmd/sbuild          CLI
internal/config     layered TOML
internal/llm        OpenAI-compat, Anthropic Messages, Gemini
internal/agent      turn loop + compact
internal/tools      file / shell / todo / web
internal/mcp        MCP client (stdio + HTTP)
internal/hooks      PreToolUse / Stop / …
internal/memory     durable markdown memory
internal/permissions
internal/session    JSONL
internal/skills     SKILL.md
internal/theme
internal/sandbox
internal/worktree
internal/plugins
internal/acp        Agent Client Protocol
internal/slash
internal/prompt
internal/ui         Bubble Tea
```

## License

MIT, see [LICENSE](LICENSE).
