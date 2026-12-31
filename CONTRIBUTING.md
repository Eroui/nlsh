# Contributing to `nlsh`

Thanks for contributing to `nlsh`. Bug fixes, safety improvements, documentation updates, and new provider backends are all welcome.

## Prerequisites

- **Go 1.27+** (matches `go.mod`)
- **`zsh`** (for interactive widget tests)
- **Python 3** (used by `test/fake_model.py` during widget tests)

## Repository Layout

| Path | Responsibility |
| --- | --- |
| `cmd/nlsh/` | CLI subcommands (`suggest`, `fix`, `explain`, `history`, `init`, `providers`, `config`, `key`, `version`) |
| `internal/engine/` | Prompt building, response parsing, secret redaction (`MaskSecrets`), and model-independent risk checks (`LocalRisk`) |
| `internal/provider/` | `Provider` interface (`Name`, `Complete`), `Anthropic` and OpenAI-compatible backends, and built-in presets |
| `internal/config/` | Config loading (`config.json`), `NLSH_*` env overrides, and macOS Keychain lookup |
| `internal/history/` | Local JSONL log of accepted suggestions (`0600`) and relevance matching |
| `shell/` | Embedded `zsh` frontend (`nlsh.zsh` and `embed.go`) |
| `test/` | `widget_test.zsh` (`zsh/zpty` integration suite) and `fake_model.py` (local mock OpenAI-compatible server) |

## Design Guardrails

- **Zero external Go dependencies:** Keep `go.mod` standard-library only unless explicitly discussed in an issue first.
- **Keep the engine decoupled:** `internal/engine/` must stay independent of `zsh` and terminal UI concerns.
- **Preserve safety invariants:**
  - `engine.LocalRisk` must never lower a risk rating returned by a model (`safe` < `caution` < `danger`).
  - `shell/nlsh.zsh` must discard pending type-ahead (`_nlsh_drain_typeahead`) before inserting a suggestion or prompting on `danger`, and must require `Enter` followed by `y` before executing `danger` commands.
- **Adding model backends:** Implement `provider.Provider` in `internal/provider/` rather than adding provider logic to `cmd/nlsh/` or `internal/engine/`.

## Local Verification

Always rebuild `bin/nlsh` after Go changes before running the interactive widget tests (`test/widget_test.zsh` invokes `bin/nlsh` directly):

```sh
go build -o bin/nlsh ./cmd/nlsh
go vet ./...
go test -race ./...
zsh test/widget_test.zsh
golangci-lint run ./...   # v2.15, same as CI
```

CI runs these checks on every pull request across Linux and macOS, along with `golangci-lint`, `govulncheck`, and `release-check` (GoReleaser snapshot build and packaging).

## Pull Requests

1. Branch off an up-to-date `main`.
2. Keep changes focused and add tests for new behavior or bug fixes.
3. Reference closed issues with `Fixes #<number>` in the PR description.
4. For security vulnerabilities, do **not** open a public issue or PR — follow [SECURITY.md](SECURITY.md) instead.
