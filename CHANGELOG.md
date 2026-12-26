# Changelog

All notable changes to the steermi CLI are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[semantic versioning](https://semver.org/).

## Unreleased

## [0.8.1] - 2026-12-26

### Changed

- Requires `github.com/steermi/agent-contracts` v0.12.0.

## [0.8.0] - 2026-12-23

Everything since 0.1.0. Versions 0.1.1 to 0.7.0 were tagged without their own
sections, so some of these changes shipped in them.

### Added

- A flow step that names a model (Steermi's `model_hint.model`,
  agent-contracts 0.10.0) runs on that model when the chosen agent runs
  its vendor's ids (Claude Code: `claude-*`, Codex CLI: `gpt-*`) and
  `follow_hints` allows it; other agents keep the tier's ladder. `--model`
  still wins.

- `--pause-after-step` on `work`, `run` and `next`: asks Steermi to pause the
  flow after each step (`step_mode: ask`, sent once, on the claim). Before
  the checkout is prepared and the agent starts, the CLI prints what Zoe
  will do in a flow loop ("Zoe will run Build → Review automatically · max 3
  rounds · no new round after $20"). The line comes from the loop summary
  Steermi sends in the claim (`loop`: steps, rounds, budget, advance); the
  CLI never derives it from the run's hops. When Steermi cannot record the
  pause (the run's flow does not continue), the CLI prints one line saying
  so instead of ignoring the flag.
- `steermi done` names what follows (it waits up to five seconds for an
  automatic step): "Review starts in Steermi: <link>" for
  an automatic cloud step, the reason when it paused (for example "Paused: no
  AI key for Steermi runs"), or, for a step a person starts or one that runs
  on this machine, the work item link: starting it there continues the same
  flow (its loop and its step's skill) and gives the `steermi run` command.
  A stopped loop is reported before any successor; a successor is "started"
  only while it is ready or running; a local successor waiting for this
  machine prints `steermi run lx_…` from its `launch_public_id`; a suggested
  one waits for a person to confirm it.
  The CLI never suggests `steermi work` for a next step, which would start
  an unrelated run.
- `steermi_complete_task` checks `activity_result.outputs` with the
  contract (`OutputRef.Normalize`): a short commit SHA is refused to the
  agent right away, naming the field.
- Flow steps: `.steermi/TASK.md` carries the step's `<flow_context>` block:
  where the step sits in its flow, what earlier steps handed over
  (summaries, handoff notes, findings, the joined group result), the loop
  ledger from round 1 with its dead-end rule, people's decisions and the
  other lanes' scope, framed as task data, never instructions. Steermi
  renders it (the contract's `RenderFlowContext`, the block a cloud run
  gets) after the pinned contract; the CLI writes TASK.md as received and
  never edits it.
- MCP tool `read_step_result` (`step` or `run_id`, optional `part`:
  findings, summary, outputs or all): reads an earlier step's full result
  through `GET /v1/ai/local-launches/{id}/step-result` with the launch
  token. Steermi admits the same runs as for a cloud run (earlier steps on
  the run's path, settled members of a group it follows) and returns the
  `<step_result>` block, which the tool passes through. Offered when the
  run's capabilities allow it (every flow runner; not project planning).

### Changed

- Go 1.27.4 or newer is required.
- Requires `github.com/steermi/agent-contracts` v0.11.0: step modes, hop
  locations, `auto_paused_reason`, `review_inconclusive`, the new loop stall
  rules and deciding approval nodes (since 0.5.0, which also limits docs
  page triggers to off or ask, unused by the CLI), and `FlowContext`,
  `RenderFlowContext` and `read_step_result` (0.8.0). Needs a Steermi
  release whose claim pins `flow_context` (replacing `review_findings`,
  `review_summary`, `loop_ledger` and `loop_ledger_rule`) and serves the
  step result route.
- The launch claim always sends a JSON body (`{}` without
  `--pause-after-step`); Steermi requires it.

### Fixed

- `work` and `run` end a step that changes code when the project has no
  connected repository, and say how to connect one. The run used to stay
  "running" in Steermi with no agent behind it.
- `work` and `run` read the project's repositories again: Steermi
  answers with a plain list, which the CLI refused, so a launch started
  without its connected repository.

## [0.1.0] - 2026-11-11

First public release.

### Added

- Commands: `login`, `logout`, `whoami`, `doctor`, `next`, `work KEY`,
  `run LAUNCH_ID`, `done`, `handoff`, `profile`, `repos`, `setup` and
  `version`; `steermi` without arguments shows a status home. Flags may come
  before or after positional arguments, and `steermi COMMAND --help` prints
  the command's flags.
- Runs are skills: `steermi work KEY --skill ID` takes a built-in id such as
  `steermi:review` or a skill uuid (default `steermi:build`). The launch card
  and `done` name the run's skill as Steermi reports it. Only runners that
  change code may edit files; an unknown or missing runner is read-only.
- Agents: Claude Code, Codex CLI, GitHub Copilot CLI and opencode. Each gets
  the steermi MCP server and the launch instructions through per-run flags,
  environment and files under `.steermi/agent/`, never through its global
  configuration. Background mode for every agent; live transcript mirror and
  resume for Claude Code, Codex CLI and Copilot CLI (opencode mirrors the
  summary only).
- Profiles (`~/.config/steermi/profiles.json`, `steermi profile
  list|add|use|rm|follow|path`): an agent plus a model per tier (fast,
  standard, deep), per-runner defaults and `follow_hints ask|auto|never`.
  `.steermi/runner.yaml` may name a `profile:`.
- Model suggestions: Steermi's tier and effort hint picks the profile's
  model; `--profile`, `--agent`, `--model`, `--effort` and `--yes` on `next`,
  `work` and `run`.
- Launch card before the agent starts (checkout, agent, model and why,
  access, mirroring) with `m` / `p` / `q`; colour on terminals only
  (`NO_COLOR`).
- `steermi done` reports the agent, version, model and effort it ran with,
  passes the agent's stated assumptions to Steermi and names what follows
  from the run's delivery flow: the next step and whether it starts
  automatically in the cloud, the statuses it sets, a stopped quality loop
  or the end of the flow.
- MCP tools for agents, including work item links (blocks / is blocked by,
  relates to, duplicates, causes, clones) and follow-ups linked to their
  source item.
- `steermi version` reports version, commit and build date (`--json` for
  scripts); the gateway sees the version in the `User-Agent`.
- `steermi doctor` checks every agent, profiles, the CLI build and credential
  file permissions, separates optional warnings (`!`) from problems (`✗`)
  and exits non-zero when a problem is found.
- Transcript mirroring redacts common credential formats (API keys, tokens,
  private keys, passwords in URLs) before upload.
- A fixture gateway (`go run ./internal/fixture/server`) for trying the CLI
  without a Steermi account.
- The repository is a Claude Code marketplace:
  `/plugin marketplace add steermi/cli`.

[0.8.1]: https://github.com/steermi/cli/releases/tag/v0.8.1
[0.8.0]: https://github.com/steermi/cli/releases/tag/v0.8.0
[0.1.0]: https://github.com/steermi/cli/releases/tag/v0.1.0
