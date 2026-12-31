# Trellis

Welcome to the 47th floor.

Congratulations on your promotion. You are now the manager to a team of agents who are thrilled to be here. Your job is now to micromanage, hold standups, and make sure that your team is working hard.

Make no mistakes.

<p>
  <img src="docs/images/office.gif" alt="Agents at work on the 47th floor" width="49%">
  <img src="docs/images/first-person.gif" alt="Walking the floor from your desk" width="49%">
</p>

## What is Trellis

Trellis is an application that runs a team of Claude Code agents as an office you can walk around.

You set the team up once, then hand it work. Trellis runs each agent's jobs on your codebase, passes results from one agent to the next, and stops to ask you whenever a decision or a risky action needs a human.

With it you can:

- **Build a team.** An agent for each part of your process (research, specs, design, building, review, release), each with its own instructions, tools and limits.
- **Run a pipeline.** Chain agents so one finishing starts the next, from an idea to a reviewed PR.
- **Work in parallel.** Many jobs at once, each in its own git worktree with its own branch and PR.
- **Stay in charge.** Allow tools, answer check-ins, sign off results and send PR review comments back, all in one place.
- **See everything.** Follow any job live, see the whole pipeline in the Flow tab, or walk the floor.

## Getting started

Download the latest build from [Releases](https://github.com/rexchoppers/trellis/releases). Trellis needs [Claude Code](https://docs.anthropic.com/en/docs/claude-code) installed and logged in, plus `git` and `gh`.

There are builds for macOS and for Windows (x64).

> [!NOTE]
> Trellis isn't signed yet, so macOS will warn you the first time you open it. Right-click the app and choose **Open**, or run `xattr -cr /Applications/Trellis.app`. On Windows, SmartScreen may warn you: choose **More info**, then **Run anyway**.

## Your first agent

Let Claude write it. Install the Trellis plugin in Claude Code:

```
/plugin install trellis --marketplace rexchoppers/trellis
```

On older Claude Code, run `/plugin marketplace add rexchoppers/trellis`, then `/plugin install trellis@trellis`.

Then ask for one, for example "make a Trellis agent that reviews PRs". It reads your `.trellis/`, asks what it needs to know, and writes the agent so it fits your teams and hand-offs.

Agents live in your project under `.trellis/`:

```
.trellis/
  trellis.yaml                          name, default model and effort, and the MCP servers agents may use
  departments/
    qa/
      department.yaml                   name, colour, order
      agents/
        quinn.md                        one agent
  places/kitchen.yaml                   somewhere for people to be
  npcs/brian.yaml                       the regulars
```

An agent is front matter for Trellis and a prompt for Claude:

```markdown
---
name: Quinn
task: Checks every PR and sends it back when it needs changes
desks: 2
permissions:
    free:
        - Read
        - Grep
        - Bash(git diff*)
    ask:
        - Bash(gh pr review*)
listens:
    - event: build.done
outcomes:
    - name: approved
      label: Approved
      publish: review.passed
    - name: changes
      label: Changes needed
      back: true
---

You are **Quinn**, the QA agent. Read the PR against its ticket and list what is missing or wrong.
```

`free` tools run straight away, `ask` tools wait for you to allow them, and anything else is refused. `build.done` from another agent starts Quinn's job; **Approved** hands the PR on, **Changes needed** sends it back to whoever built it.

### Agent file reference

| Field | What it does |
|---|---|
| `name`, `task` | Who they are and what they do, shown on the floor and in the Flow tab |
| `desks` | How many jobs can run at once (`any` for one per job) |
| `permissions` | `free` and `ask` lists of Claude Code tools, MCP tools as `server/tool` |
| `worktree`, `branches` | Run each job in its own git worktree; `own` lets the agent make its own branches and PRs |
| `steps` | Progress steps shown on the job; tools listed on a step only work during it |
| `outcomes` | How a job can end. `publish` sends an event, `with` adds fixed data, `back` returns work to the sender, `confirm` leaves the final call to you, `fields` is what the agent must report |
| `listens` | Events that start a job, with optional `when` filters on the event's data |
| `delegates` | Agents this one may start jobs for, like a project manager handing out tickets |
| `every` | Wake on a timer (for example `10m`) and check again |
| `model`, `effort` | Claude model and effort (`low`, `medium`, `high`, `xhigh`, `max`) for this agent. See [Model and effort](#model-and-effort) |
| `engine` | `codex` runs this agent on Codex in place of Claude Code. See [Codex agents](#codex-agents) |
| `instructions` | Use another file's body as the prompt, for example an existing `.claude/agents` file |

### Model and effort

Every job runs on a model at an effort level. Trellis takes the first of these that names one:

1. Your pick for the job, in the box that starts it or at the top of its conversation. A change there takes hold from your next message.
2. The agent file: `model` and `effort`.
3. The project: `model` and `effort` in `.trellis/trellis.yaml`.
4. Your defaults, at the bottom of the project menu.
5. Claude Code's settings: `model` and `effortLevel` in the project's `.claude/settings.local.json`, then `.claude/settings.json`, then your own `~/.claude/settings.json`.

A select that reads `Default (Opus)` is showing what the job would get from further down this list.

```yaml
# .trellis/trellis.yaml
name: my-project
model: sonnet
effort: high
```

### Codex agents

An agent with `engine: codex` runs its jobs on Codex. Install it and run `codex login` once.

Everything else stays the same: the same permissions, steps, outcomes and hand-offs, and the same check-ins and approvals in Trellis. Codex asks Trellis before every command, file edit and MCP call, and Trellis answers from the agent's `free` and `ask` lists.

```yaml
engine: codex
model: gpt-6.2-astra
effort: high
```

- Write rules as for Claude Code: `Bash(git diff*)` for commands, `Edit` for file edits, `server/tool` for MCP tools.
- `model` and `effort` come from the agent file only. The project and personal defaults name Claude models, so they are not used, and the pickers are hidden for these agents. With no `model`, Codex uses its own default.
- Codex also loads the MCP servers from your own Codex config. An MCP server that needs request headers is not passed on yet.
- Trellis drives Codex through its app server, which Codex marks experimental. Built against Codex 0.180.

## Build from source

### Prerequisites

- macOS 13 or newer, with the Xcode command line tools (`xcode-select --install`)
- [Go](https://go.dev/dl/) 1.26 or newer
- [Node.js](https://nodejs.org) and [pnpm](https://pnpm.io/installation)

With Homebrew:

```
brew install go node pnpm
```

`make deps` installs the `wails3` CLI into `$(go env GOPATH)/bin`, which needs to be on your `PATH`:

```
export PATH="$PATH:$(go env GOPATH)/bin"
```

### Developing

```
make deps    # wails3 CLI, Go modules, frontend packages
make dev     # run with hot reload
make check   # go vet and type-check the frontend
make build   # build build/bin/trellis.app
```

The office is modelled in Blender from Python scripts in `assets/scenes/corporate-office/`. `make models` rebuilds `office.glb` (needs Blender).

## License

MIT
