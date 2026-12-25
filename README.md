# beads-tuxedo

**A bridge between AI tasks and human tasks.**

A terminal UI for projects where an AI agent and a person share one backlog, kept in two trackers:

| Tracker | Tool | Holds |
| --- | --- | --- |
| `todo.txt` | `tuxedo` (a todo.txt CLI) | tasks for a **human**: reviews, decisions, production steps |
| beads | [`bd`](https://github.com/steveyegge/beads) | tasks for the **AI**: the detailed, dependency-aware work items |

The two lists are linked by a `src:<bead-id>` tag on the todo.txt line. `beads-tuxedo` joins them on one screen, and lets you hand any task to an AI harness (Claude Code or OpenCode) in a side terminal, with the task and its beads as context.

```
(A) 2026-01-10 Review the migration plan +beads @waiting due:2026-01-15 src:abc-x1y2z.3
     │                                                                      │
     └── what the human sees (todo.txt)                what the AI works on ──┘ (bead abc-x1y2z.3)
```

## Why

An AI agent breaks work into many small, tracked items. A human needs a short list of things that actually need *them*. Keeping both in one tracker floods one side or starves the other. Keeping them separate loses the link.

`beads-tuxedo` keeps them separate and visible together: the human list stays short and readable, each line shows the live status of the AI work behind it, and one keypress starts an agent on it.

## Features

- Lists every task in the project's `todo.txt`.
- Shows each linked bead's status as an icon on the row (loading, not found and `bd` errors have their own icons). A task can link zero, one or several beads.
- Detail panel for the selected task's beads.
- Side terminal (embedded PTY, no `tmux`) running **Claude Code** or **OpenCode** on the selected task. The prompt asks the agent to read, summarize and wait for your confirmation before changing anything.
- Live updates: the UI refreshes by itself when the agent changes either tracker.
- Never writes to your trackers. The agent does, through `tuxedo` and `bd`.

## Requirements

- Go 1.26+ (to build)
- `tuxedo` (a todo.txt CLI) and [`bd`](https://github.com/steveyegge/beads) on your `PATH`
- `claude` and/or `opencode` on your `PATH` for the side terminal
- A project directory with a `todo.txt` (and a `.beads/` database for bead status)

## Install and run

```sh
go install github.com/edgardleal/beads-tuxedo@latest
beads-tuxedo path/to/project     # defaults to the current directory
```

Or from source:

```sh
git clone https://github.com/edgardleal/beads-tuxedo
cd beads-tuxedo
go build -o beads-tuxedo . && ./beads-tuxedo ../some-project
```

## Keys

| Key | Action |
| --- | --- |
| `j` / `k`, arrows | move |
| `g` / `G` | first / last |
| `Enter` or `d` | toggle bead detail panel |
| `J` / `K` | scroll the detail panel |
| `/` | filter |
| `a` | show / hide done tasks |
| `r` | reload |
| `c` | open Claude Code on the selected task |
| `o` | open OpenCode on the selected task |
| `Tab` | switch focus between list and terminal |
| `x` | end the session |
| `q` | quit |

While the terminal has focus, every key except `Tab` goes to the agent.

> The interface text and the agent prompt are currently in Portuguese.

## How it works

`internal/tasks` (tuxedo) and `internal/beads` (bd) load data, `internal/harness` turns a task into a command, `internal/term` runs it in an emulated terminal, and `internal/ui` is the [Bubble Tea](https://github.com/charmbracelet/bubbletea) model that joins them.

- The list renders from `todo.txt` alone; bead statuses arrive asynchronously.
- `todo.txt` is watched through its directory; beads are polled (4 s while an agent runs, 30 s otherwise).
- The trackers are the single source of truth. There is no third store.

See [CLAUDE.md](CLAUDE.md) for the detailed design notes and the quirks of `tuxedo` and `bd` that shaped it.

## Development

```sh
go vet ./...
go test -race ./...
```

`e2e_test.go` drives the real binary in an emulated terminal with fake `bd`, `tuxedo` and `claude` scripts.

## License

[MIT](LICENSE)
