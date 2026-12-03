# nlsh

**Describe what you want in plain English. Get the shell command. Press Enter to run it.**

```
% ? show the 5 biggest files here
% du -ah . | sort -rh | head -n 5
[safe] Lists files and folders by size, largest first.
Enter: run   Esc: cancel   (or edit it first)

% ?? find . -name '*.log' -delete
% find . -name '*.log' -delete
[DANGER] Recursively searches the current folder and permanently deletes every .log file.
Enter, then y: run   Esc: cancel   (or edit it first)
```

nlsh plugs into zsh, so it works in the terminal you already use: iTerm2,
Terminal.app, inside tmux, over SSH. There's no new app to learn.

## What it does

- Start a line with `?`, describe what you want, and press **Enter**.
- The line is replaced by a suggested command, with a one-line explanation
  and a risk tag (`safe`, `caution`, `DANGER`).
- Start a line with `?? <command>` and press **Enter** — or press **`Ctrl+X ?`**
  on any typed line — to get a plain-English explanation and risk check for
  that command before running it.
- Press **Enter** to run it, **Esc** to cancel (your request comes back so
  you can rephrase), or edit the command first.
- Not quite right? While a suggestion is shown, clear the line (`Ctrl+U`),
  type `? <change>` (for example `? only .go files`) and press **Enter**. The
  suggestion is refined in place, keeping what you asked before. Refine as many
  times as you like; **Esc** brings back your first request.
- A command just failed? Type `? fix` and press **Enter**. nlsh sends the
  failed command line and its exit status (not its output) and suggests a
  corrected command, which you can run, edit or refine like any suggestion.
- nlsh tells the model which common tools you have (`fd`, `rg`, `jq`, `gh`,
  `bat`, ...), so it can use them and avoid the ones you don't. If a
  suggestion still starts with something your shell can't run, you get a
  warning under it.
- nlsh learns your habits. Each suggestion you run (after any edits) is kept
  in a local log, and a few past ones that match a new request are shown to
  the model as examples, so if you always pick `fd` over `find`, it learns
  that. Dangerous commands and `? fix` results are never kept. See what's
  stored with `nlsh history`, and delete it with `nlsh history clear`.
- **Nothing runs without your Enter.** Keys typed while nlsh is thinking are
  discarded, so an impatient extra Enter can't run a command you haven't seen.
- Risky commands (`rm -rf`, `sudo`, force-push, `curl | sh`, ...) are flagged
  by a built-in check even if the model calls them safe. Caution commands show
  in yellow; dangerous ones show in red and need **Enter, then `y`** to run.
- Commands you run go into your normal shell history.
- Works with **any model**: a free local model through Ollama (the default),
  Claude, OpenAI, or any OpenAI-compatible API such as Groq, OpenRouter,
  Gemini or LM Studio.

## Install

Requirements: macOS or Linux, zsh, and [Go](https://go.dev/dl/) 1.24+ to build.

```bash
git clone git@github.com:Eroui/nlsh.git ~/nlsh
cd ~/nlsh
go build -o bin/nlsh ./cmd/nlsh
echo 'source ~/nlsh/shell/nlsh.zsh' >> ~/.zshrc
```

Open a new terminal tab (or run `source ~/.zshrc`).

The zsh script finds `bin/nlsh` next to itself. To put the CLI on your PATH
as well: `ln -s ~/nlsh/bin/nlsh /opt/homebrew/bin/nlsh` (or any PATH folder).

### Pick a model

**Free and local (default):** install [Ollama](https://ollama.com) and pull a model.

```bash
brew install ollama
brew services start ollama
ollama pull qwen2.5-coder:7b
```

That's all. nlsh uses Ollama at `localhost:11434` out of the box. On a Mac
with 16 GB+ of RAM, `qwen2.5-coder:14b` gives noticeably better answers
(set `"model": "qwen2.5-coder:14b"` in the config below).

**Cloud:** get a key from the provider and store it in the macOS Keychain:

```bash
nlsh key set groq        # prompts for the key, input hidden
```

Then select the provider in the config file (next section). Or skip the
Keychain and export the provider's env var (for example `GROQ_API_KEY`).

| Provider | Default model | Key | Cost |
| --- | --- | --- | --- |
| `ollama` | `qwen2.5-coder:7b` | none | free, runs on your machine |
| `groq` | `llama-3.3-70b-versatile` | `GROQ_API_KEY` | free tier |
| `gemini` | `gemini-2.5-flash` | `GEMINI_API_KEY` | free tier |
| `openrouter` | `meta-llama/llama-3.3-70b-instruct:free` | `OPENROUTER_API_KEY` | free models available |
| `anthropic` | `claude-haiku-5-5` | `ANTHROPIC_API_KEY` | paid |
| `openai` | `gpt-4.1-mini` | `OPENAI_API_KEY` | paid |

Run `nlsh providers` to see this list, with the active one starred.

## Configure

Settings live in `~/.config/nlsh/config.json`. Every field is optional.

```json
{
  "provider": "groq",
  "model": "llama-3.3-70b-versatile",
  "send_dir_listing": true
}
```

| Field | Meaning |
| --- | --- |
| `provider` | Which backend to use (default `ollama`). |
| `model` | Override the provider's default model. |
| `send_dir_listing` | Send the names of up to 60 visible entries in the current folder so the model can refer to your files; defaults to `true` for local providers (`localhost`/loopback) and `false` for cloud providers. Hidden (dot) entries are never sent and long names are shortened. |
| `send_tool_list` | Send which of a fixed list of common tools (`fd`, `rg`, `jq`, `yq`, `gh`, `bat`, `eza`, `fzf`, `tree`, `git`, `docker`, `kubectl`, `python3`, `node`, `curl`, `wget`, `gsed`, `gawk`, `brew`) are installed; defaults to `true`. Only those names are sent, never paths or other programs. |
| `learn` | Learn from suggestions you run. Unset (default): keep the local log, and send a few relevant past ones as examples only to local providers (`localhost`/loopback). `true`: also send examples to cloud providers. `false`: keep no log and send no examples. |
| `providers` | Override a built-in provider, or add your own (below). |

**Add any OpenAI-compatible endpoint** (LM Studio, a self-hosted server, etc.):

```json
{
  "provider": "lmstudio",
  "providers": {
    "lmstudio": {
      "kind": "openai",
      "base_url": "http://localhost:1234/v1",
      "model": "qwen2.5-7b-instruct",
      "need_key": false
    }
  }
}
```

`kind` is `openai` (OpenAI wire format) or `anthropic`. For a keyed endpoint,
add `"key_env": "MY_KEY_VAR"` and `"need_key": true`, or store the key with
`nlsh key set <name>`.

**Environment variables** override the file, handy for one-off tries:

| Variable | Effect |
| --- | --- |
| `NLSH_PROVIDER` | provider name |
| `NLSH_MODEL` | model name |
| `NLSH_BASE_URL` | endpoint URL |
| `NLSH_API_KEY` | API key, only sent when `NLSH_API_KEY_PROVIDER` or `NLSH_PROVIDER` names the active provider |
| `NLSH_API_KEY_PROVIDER` | provider name that `NLSH_API_KEY` is scoped to (defaults to `NLSH_PROVIDER`) |
| `NLSH_CONFIG` | path to a different config file |
| `NLSH_BIN` | path to the `nlsh` binary used by the zsh script |
| `NLSH_HISTORY_FILE` | path to the log of accepted suggestions (default `$XDG_STATE_HOME/nlsh/history.jsonl`, i.e. `~/.local/state/nlsh/history.jsonl`) |
| `NLSH_EXPLAIN_KEY` | key binding for explaining the current buffer (default `^X?`; set empty to disable) |

Check what's in effect with `nlsh config`. Keys are looked up in this
order: scoped `NLSH_API_KEY`, the provider's own env var, then the Keychain
(service `nlsh`, account = provider name). `NLSH_API_KEY` scoping uses
`NLSH_API_KEY_PROVIDER` or `NLSH_PROVIDER` and does not inherit the `provider`
field from `config.json`. API keys are only sent over `https` (or plain `http`
to `localhost`/loopback), and cross-host redirects are refused. Remove a stored
key with `nlsh key delete <provider>`.

**Snappier Esc:** zsh waits `KEYTIMEOUT` (0.4 s by default) after Esc so
arrow keys and Alt shortcuts keep working. Add `KEYTIMEOUT=10` to
`~/.zshrc` to cut that to 0.1 s.

## Using the CLI directly

The zsh `?` prefix is one frontend. The same engine is available as a CLI:

```bash
nlsh suggest -- find files bigger than 100MB      # prints the command
nlsh suggest --format=json -- list docker containers
nlsh suggest --provider groq --model llama-3.1-8b-instant -- show disk usage
nlsh suggest --dry-run -- show disk usage         # show exact payload without calling the model
nlsh suggest --prev-request "list files" --prev-command "ls" -- only .go files   # refine an earlier suggestion
nlsh fix --status 127 -- gti status              # suggest a fix for a command that failed
nlsh explain -- find . -name '*.log' -delete      # explain a command and print its risk tag
nlsh history                                      # show the local log of accepted suggestions
nlsh history clear                                # delete it
nlsh explain --format=json -- rm -rf ./build
nlsh explain --dry-run -- rm -rf ./build
```

## Privacy

Each request sends only: your request text, the current folder path (with your
home directory replaced by `~`), your OS and your shell, which tools from a
fixed list of common ones are installed (turn off with
`"send_tool_list": false`), up to three past requests and the commands you
ran for them when learning sends examples (local providers only by default),
plus — when enabled —
the names (not contents) of up to 60 visible entries in the folder (hidden dot
entries are never sent, and long names are shortened). Folder listings default
to on only for local providers (`localhost`/loopback) and off for cloud
providers unless `"send_dir_listing": true` is explicitly set. `?? <command>`
and `Ctrl+X ?` do not send folder listings, but they send the command text
itself to the active provider; common secret patterns (`Bearer` tokens,
`*_KEY=`/`*_TOKEN=`/`*_SECRET=`/`*_PASSWORD=` values, and `mysql -p...`) are
redacted before sending and commands longer than 2,000 characters are refused,
but you should still avoid explaining lines containing secrets with a cloud
provider. `? fix` sends the last command line you ran and its exit status
(never its output), with the same secret redaction and 2,000-character limit,
plus the folder listing when that is enabled. Refining a suggestion with `? <change>` resends your earlier requests
in that chain and the commands suggested for them (the first and the last four
at most, each capped in length). With Ollama, nothing leaves your machine. The log of accepted suggestions is a local file only
you can read (mode `600`), with the same secret redaction; `"learn": false`
turns it off. Set
`"send_dir_listing": false` to disable folder listings everywhere, or run
`nlsh suggest --dry-run -- <request>` (add `--prev-request`/`--prev-command`
pairs to see a refinement) / `nlsh fix --dry-run --status <n> -- <command>` /
`nlsh explain --dry-run -- <command>`
to inspect the exact payload before sending.

## How it's built

```
cmd/nlsh            CLI that every frontend calls (`suggest`, `explain`, ...)
internal/engine     request + context -> suggestion or explanation, plus the local risk check
internal/provider   Provider interface; Anthropic and OpenAI-compatible backends
internal/config     config file, env vars, macOS Keychain
internal/history    local log of accepted suggestions, and picking relevant examples
shell/nlsh.zsh      zsh frontend ("?" suggest, "??" explain, and Ctrl+X ? binding)
```

The engine doesn't know anything about zsh or terminals, so another
frontend (a tmux popup, a standalone app) only needs to call
`nlsh suggest --format=json`. A new model backend means implementing one
method, `Complete(ctx, Request) (string, error)`, in `internal/provider`.

## Tests

```bash
go test ./...
zsh test/widget_test.zsh    # drives a real interactive zsh against a fake model
```

CI runs the same checks on every pull request and push to `main`, on Linux and
macOS: `go build`, `go vet`, `go test -race`, the zsh widget tests, and
[golangci-lint](https://golangci-lint.run) (`golangci-lint run ./...` locally).

## Uninstall

Remove the `source .../nlsh.zsh` line from `~/.zshrc`, delete the clone
and `~/.config/nlsh`, and run `nlsh key delete <provider>` for any stored keys.
