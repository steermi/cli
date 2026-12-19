# Usage

The full reference behind the [README](../README.md): launches, flags, flows,
profiles, finishing and configuration.

- [Starting work](#starting-work)
- [Flags](#flags)
- [Flows](#flows)
- [Inside the agent](#inside-the-agent)
- [Profiles and model suggestions](#profiles-and-model-suggestions)
- [Finishing](#finishing)
- [Configuration](#configuration)
- [Marketplace install](#marketplace-install)
- [Uninstall](#uninstall)

## Starting work

`run`, `work` and `next` all prepare a launch the same way:

1. Create a worktree in `~/.steermi/worktrees/<repo>/<KEY>` on the task
   branch (`--here` uses the current checkout instead).
2. Write `.steermi/TASK.md` and `.steermi/SYSTEM.md`.
3. Show a launch card: checkout, agent, model, why, access, mirroring.
4. Start your agent with the steermi MCP server.

On the launch card:

| Key | Action |
|---|---|
| Enter | start the agent |
| `m` | change the model |
| `p` | change the profile |
| `q` | leave the checkout ready without starting |

Re-running the same launch resumes the agent's conversation (Claude Code,
Codex, Copilot).

`steermi work KEY` runs `steermi:build` by default; `--skill steermi:review`
picks another skill. Skills that hand back an answer or findings (such as the
built-in Plan and Review) always run read-only; only code skills may edit.

## Flags

For `run`, `work` and `next`:

| Flag | Effect |
|---|---|
| `--profile NAME` | use this profile |
| `--agent claude\|codex\|copilot\|opencode` | use this agent |
| `--model ID` | use this model; always wins over suggestions |
| `--effort low\|medium\|high` | reasoning effort |
| `--yes` | skip the launch card prompt |
| `--no-agent` | only prepare the checkout |
| `--here` | use the current checkout, no worktree |
| `--background` | headless run (see below) |
| `--pause-after-step` | the flow waits for you after each step |

`--background` runs each agent with edit permission plus `allowed_tools` from
`.steermi/runner.yaml`: Claude Code uses `acceptEdits`, Codex
`--sandbox workspace-write`, Copilot `--allow-tool write`.

## Flows

When the run is part of a flow loop, the CLI first says what Zoe will do, for
example:

```text
Zoe will run Build → Review automatically · max 3 rounds · no new round after $20
```

The budget is checked when a round starts, so a round in progress may end
above it. If Steermi cannot record `--pause-after-step` (the run's flow does
not continue after it), the CLI says so.

On a flow step, `.steermi/TASK.md` includes a `<flow_context>` block: where
the step sits in its flow and what earlier steps handed over (summaries,
handoff notes, findings, the loop ledger), framed as task data, the same
block a cloud run gets. The agent reads any earlier step in full with the
`read_step_result` MCP tool; Steermi decides which steps the run may read.

## Inside the agent

Claude Code gets the embedded plugin:

- Slash commands: `/steermi:next`, `/steermi:work KEY`, `/steermi:done`,
  `/steermi:handoff`
- Skills: `steermi-implement`, `steermi-review`, `steermi-followups`
- The `steermi_*` MCP tools

Other agents get the same steps as instructions in the first prompt and use
the MCP tools.

| Agent | MCP + instructions | Live mirror | Resume |
|---|---|---|---|
| Claude Code | embedded plugin (`--plugin-dir`), hooks, slash commands | yes (hooks) | yes |
| Codex CLI | `-c mcp_servers.steermi.*`, first prompt | yes (rollout file) | yes |
| Copilot CLI | `--additional-mcp-config`, first prompt | yes (session log) | yes |
| opencode | `OPENCODE_CONFIG` (per-run file), first prompt | summary only | no |

Adapters pass per-run flags, environment and files under `.steermi/agent/`;
they never edit an agent's global configuration. When a run finishes, the CLI
reports the agent, version, model and effort it used; Steermi shows it as
self-reported.

## Profiles and model suggestions

A profile is an agent plus a model per tier (fast, standard, deep):

```bash
steermi profile add                       # asks: agent, name, fast/standard/deep models
steermi profile add cx --agent codex --standard gpt-… --deep gpt-…
steermi profile use cx --runner findings  # review-type skills run with Codex
steermi profile list
steermi profile follow ask|auto|never     # how to treat Steermi's suggestion
```

For every run Steermi suggests a tier and an effort:

- a skill can declare `metadata.steermi-effort: low|medium|high`;
- a second loop round, or a run after a failure, escalates;
- a flow step may also name a specific model.

The model is picked in this order:

1. `--model`: always wins.
2. The flow step's model, when the agent runs that vendor's ids as given
   (Claude Code: `claude-*`, Codex CLI: `gpt-*`).
3. The suggested tier through the profile (the nearest configured tier when
   one is missing).
4. The profile's default model, then the agent's own default.

Effort works the same way: `--effort` wins over the suggestion, and agents
without an effort control ignore it.

| Follow mode | Behavior |
|---|---|
| `ask` (default) | show the suggestion on the launch card; `m` changes the model |
| `auto` | apply it without asking |
| `never` | ignore suggestions (flow step model, tier and effort) |

Without profiles the first installed agent runs with its own default model. A
repository may name a preferred profile in `.steermi/runner.yaml`
(`profile: cx`); developers without that profile keep their own default.

## Finishing

```bash
steermi done             # push the branch, open the MR, post the summary, close the launch
steermi done --commit    # commit leftovers first
steermi handoff          # push WIP and continue the session in Steermi (cloud)
```

`steermi done` then says what the flow does next:

- **Next step continues in the cloud:** "Review starts in Steermi: <link>".
- **Next step waits for you:** the work item link. Starting it there
  continues the same flow and shows the `steermi run lx_…` command for your
  machine; once Steermi has created that launch, `done` prints the command
  itself.
- **Paused or stopped:** the reason, for example "Paused: no AI key for
  Steermi runs", or why the loop stopped.

`done` watches an automatic step for up to five seconds, so it can take that
long to return.

The ticket moves to *In review* through the merge request webhook. Finishing
a launch is not acceptance: a teammate still reviews and accepts the work in
Steermi.

## Configuration

`.steermi/runner.yaml` in a repository (shared with the team):

```yaml
profile: codex            # optional: preferred profile for this repository
allowed_tools:            # Claude Code syntax; Copilot maps Bash(x) to shell(x)
  - "Bash(make test)"
  - "Bash(go test *)"
```

Local files:

| Path | Contents |
|---|---|
| `~/.config/steermi/credentials.json` (0600) | device refresh token, cached access token |
| `~/.config/steermi/repos.json` | remote → checkout links |
| `~/.config/steermi/profiles.json` (0600) | agent profiles, follow mode |
| `~/.config/steermi/launches/<id>.json` (0600) | launch token, mirror offset |
| `~/.config/steermi/plugin/steermi` | the embedded Claude Code plugin |
| `<checkout>/.steermi/` (git-excluded) | `TASK.md`, `SYSTEM.md`, `launch.json` (ids only), `agent/` (per-run agent config, no tokens) |

Environment:

| Variable | Effect |
|---|---|
| `STEERMI_URL` | Steermi URL for self-hosted or local installations (same as `--url`) |
| `STEERMI_CONFIG_DIR` | moves the configuration directory |
| `STEERMI_TERMINAL=iTerm` | open iTerm instead of Terminal on macOS |
| `NO_COLOR` | turn colour off (output is plain when piped) |

`steermi setup` registers `steermi://launch/<id>` links (macOS, Linux).

## Marketplace install

The plugin is also a Claude Code marketplace:

```text
/plugin marketplace add steermi/cli
/plugin install steermi@steermi
```

When it is installed, `steermi run` does not load its embedded copy a second
time. The marketplace copy calls `steermi` from your `PATH`.

## Uninstall

1. `steermi logout`
2. Revoke the device in Steermi (**Settings → Devices**).
3. Delete the binary, `~/.config/steermi` and, if you used it,
   `~/.steermi/worktrees`.
