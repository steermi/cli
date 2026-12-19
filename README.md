# steermi CLI

Work on [Steermi](https://steermi.com) tasks with your own coding agent, on
your own machine and subscription. Steermi supplies the context (ticket,
docs, workflow instructions) and tools over MCP; your session is mirrored so
the team can follow it.

**Agents:** [Claude Code](https://claude.com/claude-code) · Codex CLI ·
GitHub Copilot CLI · opencode<br>
**Platforms:** macOS, Linux (amd64, arm64)<br>
**Status:** pre-1.0. Commands and config paths are stable; flags may change
between minor versions ([CHANGELOG](CHANGELOG.md)). Needs a Steermi account.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/ecosystem-detailed-dark.svg">
    <img alt="Steermi as your team uses it: the steermi CLI on your machine runs your coding agent and mirrors the session to steermi.com. In the browser your team works with boards and cycles, skills and flows, live Zoe sessions and reviews; Zoe runs in the cloud on your organization's own model keys (BYOK) with providers such as Anthropic, OpenAI, Google Gemini, DeepSeek, Z.ai and OpenRouter, runs routines, opens branches and merge requests on GitHub or GitLab and connects to Jira, Slack, Teams, Discord and Google Chat. The CLI and Steermi share the open-source agent-contracts module." src="docs/images/ecosystem-detailed-light.svg" width="100%">
  </picture>
</p>

## Install

```bash
go install github.com/steermi/cli/cmd/steermi@latest   # Go 1.27.4+
```

Or grab an archive from [releases](https://github.com/steermi/cli/releases),
verify it and put `steermi` on your `PATH`:

```bash
sha256sum --check --ignore-missing checksums.txt        # macOS: shasum -a 256 -c
gh attestation verify steermi_*_$(uname -s)_$(uname -m).tar.gz --repo steermi/cli
tar -xzf steermi_*_$(uname -s)_$(uname -m).tar.gz steermi
install -m 0755 steermi ~/.local/bin/steermi
```

Requires `git` and at least one logged-in agent; `steermi doctor` checks them.

## Quick start

```bash
steermi login            # approve this device in the browser (--no-browser over SSH)
steermi repos link       # inside a checkout, so launches find it from anywhere
steermi next             # pick up work from your current cycle
steermi done             # push, open the MR, post the summary
```

Self-hosted or local Steermi: `--url https://…` or `STEERMI_URL`.

## Commands

| Command | What it does |
|---|---|
| `steermi` | status: active launch, next work, installed agents |
| `steermi next [--all]` | your cycle: continue / up next / pick up (`--all`: outside the cycle too) |
| `steermi work STE-123` | start a task (default skill `steermi:build`, `--skill` to change) |
| `steermi run lx_…` | start a launch created in Steermi ("Work locally") |
| `steermi done [--commit]` | push, open the MR, post the summary, close the launch |
| `steermi handoff` | push WIP and continue the session in Steermi (cloud) |
| `steermi profile …` | agents and models per tier ([details](docs/usage.md#profiles-and-model-suggestions)) |
| `steermi doctor` | check agents, git, login and this checkout |

`run`, `work` and `next` create a worktree on the task branch, show a launch
card (agent, model, access, mirroring) and start your agent with the steermi
MCP server. Re-running a launch resumes the conversation. Plan and Review
skills always run read-only; only code skills edit. Flags, flows and the
launch card: [docs/usage.md](docs/usage.md).

## What leaves your machine

- **Task context** is downloaded with a launch token scoped to that one task.
- **Your agent's transcript** is mirrored to the task's Steermi session.
  Known credential formats are replaced with `[REDACTED]` first; treat that
  as a safety net and keep secrets out of agent sessions.
- **Git credentials** never leave: `git push` uses your own.
- **Model usage** runs on your own agent subscription or keys.
- **On finish:** agent name, version, model and effort (shown as
  self-reported).

Finishing a launch is not acceptance: a teammate still reviews and accepts
the work in Steermi.

## Documentation

| | |
|---|---|
| [Usage](docs/usage.md) | flags, flows, profiles, configuration, marketplace install, uninstall |
| [Architecture](docs/architecture.md) | launches, plugin, MCP tools, mirror, hosted service |
| [Development](docs/development.md) | build and test against a local fixture gateway, no account needed |
| [Troubleshooting](docs/troubleshooting.md) | common errors |
| [Releasing](docs/releasing.md) | maintainers' checklist |

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md); `make check` runs what CI runs.
Security: [SECURITY.md](SECURITY.md). Questions: Discussions.

[Apache-2.0](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md)
