<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/banner-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/banner-light.svg">
  <img alt="nlsh — Plain English in. Shell commands out. Right in your zsh." src="docs/assets/banner-dark.svg" width="880">
</picture>

<br/>

[![CI](https://github.com/Eroui/nlsh/actions/workflows/ci.yml/badge.svg)](https://github.com/Eroui/nlsh/actions/workflows/ci.yml)
[![Security](https://github.com/Eroui/nlsh/actions/workflows/security.yml/badge.svg)](https://github.com/Eroui/nlsh/actions/workflows/security.yml)
[![Release](https://img.shields.io/github/v/release/Eroui/nlsh?style=flat-square&color=2ea44f)](https://github.com/Eroui/nlsh/releases/latest)
![Go 1.27+](https://img.shields.io/badge/Go-1.27%2B-00ADD8?style=flat-square&logo=go&logoColor=white)
![Zero Dependencies](https://img.shields.io/badge/dependencies-zero%20(stdlib%20only)-2ea44f?style=flat-square)
![Shell zsh](https://img.shields.io/badge/zsh-macOS%20%26%20Linux-161B22?style=flat-square&logo=gnu-bash&logoColor=white)
[![License: MIT](https://img.shields.io/badge/license-MIT-38BDF8?style=flat-square)](LICENSE)

<p>
  <strong>Describe what you want in plain English. Get the shell command. Press Enter to run it.</strong>
</p>

<p>
  <a href="#interactive-walkthroughs">Walkthroughs</a> ·
  <a href="#quick-start">Quick Start</a> ·
  <a href="#configuration--cli">Configuration</a> ·
  <a href="#safety--privacy">Safety &amp; Privacy</a> ·
  <a href="#how-its-built">Architecture</a>
</p>

<img src="docs/assets/demo-hero.svg" alt="Interactive terminal demo showing ? suggest, ? refine, and ?? DANGER confirmation" width="860">

</div>

<br/>

`nlsh` plugs directly into `zsh`, so it works in the terminal you already use — iTerm2, Terminal.app, inside tmux, or over SSH. There's no new app to learn.

## Command & Shortcut Cheat Sheet

| Type or press | What `nlsh` does | Keys after result |
| --- | --- | --- |
| `? <request>` + **Enter** | Suggests a shell command with a one-line explanation and risk tag | **Enter** run · **Esc** restore request · edit first |
| `? <change>` + **Enter** | Refines the currently shown suggestion in place *(after `Ctrl+U`)* | **Enter** run · **Esc** restore original request |
| `? fix` + **Enter** | Fixes the previous failed command using its line and exit code | **Enter** run · **Esc** restore request |
| `?? <command>` + **Enter** | Explains a command and checks its risk before running | **Enter** run · **Esc** cancel |
| **`Ctrl+X ?`** | Explains whatever is already in your prompt buffer in place | **Enter** run · **Esc** restore line |

## Interactive Walkthroughs

<details open>
<summary><strong>Fix a failed command with <code>? fix</code></strong> — recover from typos or missing flags without sending command output</summary>
<br/>
<div align="center">
  <img src="docs/assets/demo-fix.svg" alt="Demo of ? fix correcting gti status to git status" width="860">
</div>
<br/>

After any command exits non-zero, type `? fix` and press **Enter**. `nlsh` sends only the failed command line and its exit status (never its stdout/stderr) and suggests a fix you can run, edit, or refine like any suggestion.

</details>

<details>
<summary><strong>Explain any typed line with <code>Ctrl+X ?</code> &amp; spot missing tools</strong> — inline risk check and <code>PATH</code> awareness</summary>
<br/>
<div align="center">
  <img src="docs/assets/demo-explain.svg" alt="Demo of Ctrl+X ? caution highlight and missing-tool PATH warning" width="860">
</div>
<br/>

`nlsh` tells the model which common tools you have (`fd`, `rg`, `jq`, `gh`, `bat`, ...), so it prefers tools already on your machine and avoids ones you don't. If a suggestion still starts with something your shell can't run, `nlsh` warns you right under the suggestion.

</details>

<details>
<summary><strong>Learn your command habits locally</strong> — prefer <code>fd</code> over <code>find</code> automatically with <code>nlsh history</code></summary>
<br/>

Each suggestion you run (after any edits you make) is logged locally. For future requests, up to three matching past examples are shown to the model as style guidance, so if you consistently pick `fd` over `find`, `nlsh` adapts automatically.

- Dangerous commands (rated so by the model or the built-in check) and `? fix` results are **never** logged, and stored entries that the built-in check flags as dangerous are never shown to the model as examples.
- Inspect stored entries anytime: `nlsh history`
- Clear the log anytime: `nlsh history clear`
- See [`learn`](#configuration--cli) below to keep everything strictly local (default) or disable logging altogether.

</details>

## What It Does

- Start a line with `?`, describe what you want, and press **Enter** — the line is replaced by a suggested command, a one-line explanation, and a risk tag (`safe`, `caution`, `DANGER`).
- Start a line with `?? <command>` and press **Enter** — or press **`Ctrl+X ?`** on any typed line — to get a plain-English explanation and risk check before running it.
- Press **Enter** to run it, **Esc** to cancel (your request comes back so you can rephrase), or edit the command directly in `zsh`.
- Clear the line (`Ctrl+U`) while a suggestion is shown and type `? <change>` (for example `? only .go files`) to refine in place as many times as you like; **Esc** brings back your first request.
- Type `? fix` after a failure to suggest a fix from the failed command line and exit status (never command output).
- Shares installed common tool names (`fd`, `rg`, `jq`, `gh`, `bat`, ...) and warns under the suggestion if a command isn't runnable in your shell.
- Learns accepted suggestions in a local file (`nlsh history` / `nlsh history clear`).
- **Nothing runs without your Enter.** Keys typed while `nlsh` is thinking are discarded, so an impatient extra Enter can't run a command you haven't seen.
- Risky commands (`rm -rf`, `sudo`, force-push, `curl | sh`, ...) are flagged by a built-in check even if the model calls them safe, and only commands made of known read-only programs (`ls`, `cat`, `grep`, `git status`, ...) can be tagged `safe`.
- Commands you run go into your normal shell history.
- Works with **any model**: a free local model through Ollama (default), Claude, OpenAI, or any OpenAI-compatible API such as Groq, OpenRouter, Gemini, or LM Studio.

## Quick Start

> **Requirements:** macOS or Linux and `zsh`. ([Go](https://go.dev/dl/) 1.27+ is needed only if installing via `go install` or building from source.)

### Homebrew (macOS & Linux)

```bash
brew install Eroui/tap/nlsh
echo 'eval "$(nlsh init zsh)"' >> ~/.zshrc
```

Published via the [`Eroui/homebrew-tap`](https://github.com/Eroui/homebrew-tap) cask (macOS & Linux, `arm64` & `amd64`). Update later with `brew upgrade nlsh`.

### Go install (macOS & Linux)

```bash
go install github.com/Eroui/nlsh/cmd/nlsh@latest
echo 'eval "$(nlsh init zsh)"' >> ~/.zshrc
```

*(Make sure `$(go env GOPATH)/bin` is on your `PATH`.)*

Open a new terminal tab (or run `source ~/.zshrc`).

<details>
<summary><strong>Linux <code>.deb</code> / <code>.rpm</code> &amp; prebuilt tarballs (GitHub Releases)</strong></summary>
<br/>

Download the archive or package for your OS/architecture (`darwin` or `linux`, `amd64` or `arm64`) from [GitHub Releases](https://github.com/Eroui/nlsh/releases):

```bash
# Debian / Ubuntu
sudo apt install ./nlsh_*_linux_amd64.deb

# Fedora / RHEL
sudo dnf install ./nlsh_*_linux_amd64.rpm
```

Then enable the `zsh` integration:

```bash
echo 'eval "$(nlsh init zsh)"' >> ~/.zshrc
```

To verify a downloaded archive or package against the release checksums and GitHub build provenance attestation:

```bash
# Checksum verification
sha256sum --ignore-missing -c checksums.txt   # or: shasum -a 256 --ignore-missing -c checksums.txt

# Build provenance attestation (requires GitHub CLI)
gh attestation verify ./nlsh_* --repo Eroui/nlsh
```

</details>

<details>
<summary><strong>Build from source</strong></summary>
<br/>

```bash
git clone git@github.com:Eroui/nlsh.git ~/nlsh
cd ~/nlsh
go build -o bin/nlsh ./cmd/nlsh
echo 'source ~/nlsh/shell/nlsh.zsh' >> ~/.zshrc
```

The zsh script finds `bin/nlsh` next to itself. To put the CLI on your `PATH` as well:

```bash
ln -s ~/nlsh/bin/nlsh /opt/homebrew/bin/nlsh   # or any folder on your PATH
```

</details>

> [!TIP]
> **Snappier Esc:** `zsh` waits `KEYTIMEOUT` (0.4 s by default) after `Esc` so arrow keys and `Alt` shortcuts keep working. Add `KEYTIMEOUT=10` to `~/.zshrc` to cut that delay to 0.1 s.

### Pick a Model

<details open>
<summary><strong>Option A — Free &amp; Local with Ollama (default)</strong></summary>
<br/>

Install [Ollama](https://ollama.com) and pull a coding model:

```bash
brew install ollama
brew services start ollama
ollama pull qwen2.5-coder:7b
```

That's all — `nlsh` uses Ollama at `localhost:11434` out of the box. On a Mac with 16 GB+ of RAM, `qwen2.5-coder:14b` gives noticeably better answers (`"model": "qwen2.5-coder:14b"` in `~/.config/nlsh/config.json`).

</details>

<details>
<summary><strong>Option B — Cloud Providers (Groq, Gemini, OpenRouter, Anthropic, OpenAI)</strong></summary>
<br/>

On **macOS**, store a provider API key in the Keychain (input hidden):

```bash
nlsh key set groq
```

`nlsh key set` uses the macOS `security` Keychain CLI, so on **Linux** (or if you prefer environment variables on macOS) export the provider's environment variable instead, for example `export GROQ_API_KEY=...`. Then select the provider in `~/.config/nlsh/config.json`.

| Provider | Default model | Key | Cost |
| --- | --- | --- | --- |
| `ollama` | `qwen2.5-coder:7b` | none | free, runs on your machine |
| `groq` | `openai/gpt-oss-120b` | `GROQ_API_KEY` | free tier |
| `gemini` | `gemini-2.5-flash` | `GEMINI_API_KEY` | free tier |
| `openrouter` | `meta-llama/llama-3.3-70b-instruct:free` | `OPENROUTER_API_KEY` | free models available |
| `anthropic` | `claude-haiku-5-5` | `ANTHROPIC_API_KEY` | paid |
| `openai` | `gpt-6-luna` | `OPENAI_API_KEY` | paid |

Run `nlsh providers` to see this list, with the active provider starred.

</details>

<details>
<summary><strong>Option C — Custom OpenAI-compatible or Anthropic Endpoint (LM Studio, self-hosted)</strong></summary>
<br/>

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

`kind` is `openai` (OpenAI wire format) or `anthropic`. For a keyed endpoint, add `"key_env": "MY_KEY_VAR"` and `"need_key": true` (and export `MY_KEY_VAR`), or on macOS store the key in Keychain with `nlsh key set <name>`.

</details>

## Configuration & CLI

Settings live in `~/.config/nlsh/config.json`. Every field is optional:

```json
{
  "provider": "groq",
  "model": "openai/gpt-oss-120b",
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
| `providers` | Override a built-in provider, or add your own custom endpoint. |

<details>
<summary><strong>Environment variables &amp; API key lookup rules</strong></summary>
<br/>

Environment variables override `config.json`, handy for one-off tries:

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
| `NLSH_NO_KEYCHAIN` | set to any non-empty value to skip the macOS Keychain lookup |

Check what's in effect with `nlsh config`.

- **Lookup order:** scoped `NLSH_API_KEY`, the provider's own env var, then the macOS Keychain (service `nlsh`, account = provider name; set `NLSH_NO_KEYCHAIN` to any non-empty value to skip Keychain lookup).
- `NLSH_API_KEY` scoping uses `NLSH_API_KEY_PROVIDER` or `NLSH_PROVIDER` and does not inherit the `provider` field from `config.json`.
- API keys are only sent over `https` (or plain `http` to `localhost`/loopback), and cross-host redirects are refused.
- On macOS, remove a stored Keychain key with `nlsh key delete <provider>`.

</details>

<details>
<summary><strong>Using the CLI directly</strong> — scripting, JSON output, and <code>--dry-run</code> inspection</summary>
<br/>

The zsh `?` prefix is one frontend. The same engine is available directly from the CLI:

```bash
nlsh suggest -- find files bigger than 100MB                                     # prints the command
nlsh suggest --format=json -- list docker containers
nlsh suggest --provider groq --model openai/gpt-oss-20b -- show disk usage
nlsh suggest --dry-run -- show disk usage                                        # show exact payload without calling the model
nlsh suggest --prev-request "list files" --prev-command "ls" -- only .go files   # refine an earlier suggestion
nlsh fix --status 127 -- gti status                                              # suggest a fix for a command that failed
nlsh explain -- find . -name '*.log' -delete                                     # explain a command and print its risk tag
nlsh history                                                                     # show the local log of accepted suggestions
nlsh history clear                                                               # delete it
nlsh init zsh                                                                    # print zsh integration for eval "$(nlsh init zsh)"
nlsh version                                                                     # print the installed version
nlsh explain --format=json -- rm -rf ./build
nlsh explain --dry-run -- rm -rf ./build
```

</details>

## Safety & Privacy

> [!IMPORTANT]
> **Nothing executes without explicit confirmation.** Type-ahead keys entered while waiting on a model are discarded (`_nlsh_drain_typeahead`), and the built-in `LocalRisk` check can never downgrade a risk rating. `LocalRisk` flags known risky patterns, and tags a command `safe` only when every program in it is a known read-only one (`ls`, `cat`, `grep`, `find` without `-delete`/`-exec`, `git status`/`log`/`diff`, ...). Anything else, such as `sed -i`, `bash ./install.sh`, `npx` or `make`, is at least `caution`, whatever the model says.

| Risk tag | Prompt styling | Confirmation needed |
| --- | --- | --- |
| `safe` | Default color | **Enter** to run, **Esc** to cancel |
| `caution` | Yellow highlight | **Enter** to run, **Esc** to cancel |
| `DANGER` | **Bold red** highlight | **Enter**, then explicit **`y`** to run |

<details>
<summary><strong>Full privacy &amp; data handling details</strong> — exact payload rules, redaction, and <code>--dry-run</code></summary>
<br/>

Each request sends only:
- Your request text, your OS, your shell, and the current folder path (with your home directory replaced by `~`).
- Which tools from the fixed common-tools list are installed (turn off with `"send_tool_list": false`).
- Up to three past requests and accepted commands when learning sends examples (local providers only by default).
- When `send_dir_listing` is enabled: the names (not contents) of up to 60 visible entries in the current folder (hidden dot entries are never sent, and long names are shortened). Directory listings default to `true` only for local providers (`localhost`/loopback) and `false` for cloud providers unless `"send_dir_listing": true` is explicitly set.

Additional safeguards:
- `?? <command>` and `Ctrl+X ?` do **not** send folder listings, though they send the command text itself to the active provider.
- Common secret patterns are redacted before sending: `Authorization:` headers of any scheme (whole multi-part values such as `Digest` or `AWS4-HMAC-SHA256`), `X-...-Key`/`...-Token` and `Cookie` headers, `curl -b` cookies, `*_KEY=`/`*_TOKEN=`/`*_SECRET=`/`*_PASSWORD=`/`*_PAT=` values, `user:password@` in URLs, `curl -u user:pass`, `--password`/`--token`/`--pat`/`--api-key`/`--private-key` values, and `-p` passwords for `mysql`, `docker login` and `sshpass`. This applies to your request text, refinements and the earlier suggestions resent with them too. Commands longer than 2,000 characters are refused — though you should still avoid explaining lines containing secrets with a cloud provider.
- `? fix` sends only the last command line you ran and its exit status (**never its output**), with the same secret redaction and 2,000-character limit, plus the folder listing when enabled.
- Refining a suggestion with `? <change>` resends your earlier requests in that chain and the commands suggested for them (the first and the last four at most, each capped in length).
- With Ollama, nothing leaves your machine.
- The log of accepted suggestions is stored in a user-only local file (mode `600`) with the same secret redaction; `"learn": false` turns it off. A line you type by hand after clearing a suggestion (other than `? <change>`) is treated as your own command: it gets no danger prompt and is not logged under that suggestion's request. The same goes for a line picked from shell history. If a `danger` suggestion itself comes back (undo, yank, `push-line`, history), it still needs its `y` until you have confirmed it once.

Set `"send_dir_listing": false` to disable folder listings everywhere, or inspect any exact request payload locally before sending:

```bash
nlsh suggest --dry-run -- <request>              # add --prev-request / --prev-command pairs for refinements
nlsh fix --dry-run --status <n> -- <command>
nlsh explain --dry-run -- <command>
```

</details>

## How It's Built

```mermaid
flowchart LR
  ZSH["shell/nlsh.zsh — ZLE widgets and hooks"] --> CLI["cmd/nlsh — suggest, fix, explain, history"]
  CLI --> ENG["internal/engine — BuildRequest, Parse, LocalRisk, MaskSecrets"]
  CLI --> CFG["internal/config — JSON, Env, Keychain"]
  CLI --> HIST["internal/history — JSONL log and habit matching"]
  CLI --> PROV["internal/provider — Provider.Complete"]
  PROV --> LOCAL["Ollama / Local OpenAI"]
  PROV --> CLOUD["Groq, Gemini, OpenRouter, Anthropic, OpenAI"]
```

| Package | Responsibility |
| --- | --- |
| `cmd/nlsh` | CLI entrypoint (`suggest`, `fix`, `explain`, `history`, `init`, `providers`, `config`, `key`, `version`) |
| `internal/engine` | Request & context building, response parsing, secret redaction, local risk guard |
| `internal/provider` | `Provider` interface (`Anthropic` and OpenAI-compatible backends + built-in presets) |
| `internal/config` | Config loading (`config.json`), `NLSH_*` env overrides, macOS Keychain lookup |
| `internal/history` | Local JSONL store of accepted suggestions (`0600`) and relevance matching |
| `shell/` | Embedded interactive `zsh` frontend (`nlsh.zsh` + `embed.go`: `?`, `? <change>`, `? fix`, `??`, `Ctrl+X ?`) |

The engine doesn't know anything about `zsh` or terminals, so another frontend (a tmux popup, a standalone app) only needs to call `nlsh suggest --format=json`. Adding a new model backend means implementing one method, `Complete(ctx, Request) (string, error)`, in `internal/provider`.

## Tests & Maintenance

```bash
go test ./...
zsh test/widget_test.zsh    # drives a real interactive zsh against a fake model
```

CI runs on every pull request and push to `main` across Linux and macOS: `go build`, `go vet`, `go test -race`, `zsh test/widget_test.zsh`, [golangci-lint](https://golangci-lint.run) (`golangci-lint run ./...`), `govulncheck`, and `release-check` (GoReleaser snapshot build and packaging). Pushing a `v*` tag triggers automated GitHub Releases, [`Eroui/homebrew-tap`](https://github.com/Eroui/homebrew-tap) cask updates, and build provenance attestations.

See [CONTRIBUTING.md](CONTRIBUTING.md) for contributor guidelines and [SECURITY.md](SECURITY.md) for reporting security vulnerabilities privately.

<details>
<summary><strong>Uninstall</strong></summary>
<br/>

1. Remove `eval "$(nlsh init zsh)"` (or `source .../nlsh.zsh`) from `~/.zshrc`.
2. Uninstall via `brew uninstall nlsh`, delete `~/nlsh`, or remove the binary, along with `~/.config/nlsh` and optionally `~/.local/state/nlsh`.
3. On macOS, run `nlsh key delete <provider>` for any stored Keychain keys before deleting the binary.

</details>
