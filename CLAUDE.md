# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

A Go terminal UI that joins two task trackers used side by side in one project:

- **todo.txt**, managed with [`tuxedo`](#tuxedo): tasks for a **human** to review.
- **beads**, managed with [`bd`](#beads-bd): tasks for the **AI**.

Required behavior:

1. List every task in the project's `todo.txt`.
2. When a task references a bead, load the bead's status and show it with an icon/emoji on the row.
3. Open a detail panel for the selected task's bead(s).
4. Open a side terminal running an AI harness (Claude Code or OpenCode) to work on the selected task. The harness receives the selected todo.txt line and its bead(s) as context.
5. When the harness changes a task in either tracker, the UI updates by itself.

## Commands

The current Charm libraries need Go 1.26. With an older `go` on the machine, `GOTOOLCHAIN=auto` (the default) downloads it.

```sh
go build -o beads-tuxedo . && ./beads-tuxedo ../some-project   # defaults to the cwd
go vet ./...
go test -race ./...                                # the terminal is concurrent: keep -race
go test -race -run TestHarnessChangesReachTheList . # single test
```

For manual testing, point it at any project with a `todo.txt` and `.beads/`. Treat real data as read-only: copy `todo.txt` elsewhere to test writes, and never copy private task contents into fixtures.

## The link between the trackers

A todo.txt line references beads through `src:<bead-id>` tags:

```
(A) 2026-01-10 Review the thing +beads @waiting due:2026-01-15 src:abc-x1y2z.3 +Project @context
```

- A line can have **zero, one or several** `src:` tags, so the model is task → list of beads.
- Take the whole token after `src:` as the ID. Shapes vary (`est-c5luf`, `est-lvl02.13.1`, `est-mol-4md1`) and the prefix is per project, so do not match on it.
- `+beads` marks origin only; it is not the link. IDs in the description text are not links either.
- The two states are independent: a done todo line can point to an open bead and vice versa. Show both rather than deriving one from the other.

Other tags in use: `due:`, `t:` (threshold: tuxedo hides the task until that date), `rev:` (last review), `@waiting` (blocked on the human), `@roadmap`, `@someday`.

## External tool behavior

Observed with `tuxedo` 2026.12.1 and `bd` 1.3.4. Both are used as CLIs with `--json`.

### tuxedo

- `tuxedo list --json` returns an array of every line in the todo file, including done tasks and those hidden by a future `t:`. `listall --json` instead returns an object with separate `todo` and `done` arrays (`done` is `done.txt`). Task objects have `n`, `raw`, `done`, `priority`, `created`, `completed`, `projects`, `contexts`, `due`, `t`, `rec`. There is no field for `src:`; parse it from `raw`.
- `n` is the 1-based file line and shifts on delete/archive. Re-list and match on `raw` immediately before any mutation; never use a cached `n`.
- File resolution: `./todo.txt` in the working directory wins over `TODO_FILE`/`TODO_DIR`. If nothing resolves, read commands **silently return a sample file**, so check that the target file exists first and run with the project directory as cwd.
- For mutations the exit code is authoritative, not `"ok"` in the JSON. `del` prompts unless given `-f`, even with `--json`; `edit` opens an editor.

### beads (`bd`)

- **Query with `bd list`, not `bd show`**: `show` costs about 1 s *per ID* (75 IDs took 69 s), while `bd --readonly list --id=a,b,c --all --limit=0 --json` returns the same fields for all of them in about 1 s. Without `--all` closed beads are missing; without `--limit=0` it stops at 50.
- Even so, never call it on the UI thread or once per row, and keep a single call in flight: three concurrent reads took 11 s.
- **Reads write to disk**: even with `--readonly`, `show` and `list` update `.beads/embeddeddolt/**` (and `show` updates `.beads/last-touched`). A file watcher on `.beads/` that triggers a `bd` read is an infinite loop.
- Unknown IDs are silently absent from the `list` result (all unknown gives `[]`, exit 0), so compare against what was requested.
- Statuses are extensible per project. Built-in: `open`, `in_progress`, `blocked`, `deferred`, `closed`, `pinned`, `hooked`. Projects add their own (e.g. `backlog`), so list them with `bd statuses` and give unknown ones a fallback icon.
- `bd` finds the database from the cwd; use `-C <project-dir>` to be explicit.

## Architecture

`internal/tasks` (tuxedo) and `internal/beads` (bd) load data, `internal/harness` turns a task into a command, `internal/term` runs that command in an emulated terminal, and `internal/ui` is the Bubble Tea model joining them. UI text and the harness prompt are in Portuguese; code and comments are in English.

- **Render first, enrich later.** The list appears from `todo.txt` alone; bead statuses arrive asynchronously. A row distinguishes loading ⏳, not found ❓ and `bd` error ❗ from real statuses.
- **Refresh.** `todo.txt` is watched through its directory, since tools replace the file by renaming. Beads are polled (4 s while a harness runs, 30 s otherwise) and refetched when it exits. Do not watch `.beads/`.
- **The trackers are the source of truth.** The app never writes to them. The harness does, through `tuxedo` and `bd`, and the UI notices through refresh. Do not parse harness output to infer status, and do not keep a third store.
- **A task has no stable identity**: its line number and text both change. `tasks.Find` re-locates the selected task and the session's task after every reload.
- **Harness.** The prompt is one argv element, never a shell string, because task text is free-form. It tells the AI to summarize and wait for confirmation, since these tasks are often production steps or human decisions; keep that. The cwd is the project that owns the `todo.txt`. OpenCode's `--prompt` flag is unverified (not installed here).
- **The side terminal is a PTY embedded in the app** (`creack/pty` + `charm.land/cvt`). Do not use or depend on `tmux`. While it has the focus every key except Tab goes to the harness, Ctrl+C and Shift+Tab included.
- **Emulator input must keep being drained** (`queueInput`/`writeInput` in `internal/term`): its pipe is unbuffered, so otherwise a reply to a terminal query deadlocks it and a program that stops reading freezes the UI.

`e2e_test.go` runs the real binary inside `internal/term` with fake `bd`, `tuxedo` and `claude` scripts. Use the same approach to look at the UI without a real terminal.
