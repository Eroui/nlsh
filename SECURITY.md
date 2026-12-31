# Security Policy

## Supported Versions

Security fixes are applied to `main` and shipped in the next release. Only the latest release is supported.

| Version | Supported |
| --- | --- |
| Latest release | Yes |
| `main` | Yes |
| Older releases | No |

## Reporting a Vulnerability

Please report security vulnerabilities **privately** using GitHub Private Vulnerability Reporting:

https://github.com/Eroui/nlsh/security/advisories/new

**Please do not open a public GitHub issue or pull request** containing exploit payloads, credentials, or sensitive reproduction steps.

When filing an advisory, please include:
- `nlsh version` output, OS/architecture, and `zsh --version`
- A description of the issue and its impact
- Minimal steps to reproduce (or a proposed fix, if you have one)

## Security Boundaries

`nlsh` is designed around these invariants:
- **Explicit confirmation before execution:** Pending type-ahead is discarded before showing a suggestion or prompting on `danger`, and suggestions or explained commands shown as `danger` require `Enter` followed by an explicit `y`. The rating is not recalculated if you edit the line afterwards, and lines you type yourself are not checked.
- **Monotonic local risk floor:** `LocalRisk` can raise a model's risk rating (`safe` < `caution` < `danger`) but never lower it. A command is only tagged `safe` when every simple command matches the read-only allowlist.
- **Outbound and history redaction:** Common secret patterns are redacted before requests are sent to a provider or logged locally, and API keys are only sent over `https` (or `http` to `localhost`/loopback).

### Out of Scope
- Behavior or privacy policies of third-party LLM providers configured by the user (use Ollama to keep requests local).
- Damage caused by commands a user explicitly confirmed and ran, unless `nlsh` showed the wrong command or gave it a lower risk rating than the boundaries above promise. Those reports are in scope.
