# Security Policy

## Supported Versions

Security fixes are applied to `main` and released on the latest `0.1.x` tag.

| Version | Supported |
| --- | --- |
| Latest release (`0.1.x`) | Yes |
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
- **Explicit confirmation before execution:** Pending type-ahead is discarded before showing a suggestion or prompting on `danger`, and `danger` commands require `Enter` followed by an explicit `y`.
- **Monotonic local risk floor:** `LocalRisk` can raise a model's risk rating (`safe` < `caution` < `danger`) but never lower it. A command is only tagged `safe` when every simple command matches the read-only allowlist.
- **Outbound and history redaction:** Common secret patterns are redacted before requests are sent to a provider or logged locally, and API keys are only sent over `https` (or `http` to `localhost`/loopback).

### Out of Scope
- Behavior or privacy policies of third-party LLM providers configured by the user (use Ollama to keep requests local).
- Damage caused by commands a user explicitly confirmed and ran.
