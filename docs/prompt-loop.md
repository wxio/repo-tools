# prompt-loop

Watches a report queue directory, validates each queued prompt, chooses
the git worktree for the named feature, runs the coding agent
non-interactively, and writes the run record and output back beside the
report.

```sh
repo-tools prompt-loop --bugs .bugreports --workspace .
repo-tools prompt-loop --bugs .bugreports --workspace . --once
```

| flag          | default       | what it sets                                               |
|---------------|---------------|------------------------------------------------------------|
| `--bugs`      | `.bugreports` | the reports directory holding `prompts/` and the heartbeat |
| `--workspace` | `.`           | any worktree inside the target git repository              |
| `--agent`     | `claude`      | the coding agent binary to run                             |
| `--once`      | `false`       | process the current queue once and exit                    |
| `--poll`      | `2s`          | poll fallback interval beside OS directory watch           |
| `--heartbeat` | `30s`         | how often `<bugs>/.prompt-loop.json` is rewritten          |

## 1. The queue and the heartbeat

The loop creates `<bugs>/prompts/` if absent and watches it for `*.json`
files, ignoring dotfiles (temp files) and `*.failed.json` sidecars. On
Linux it watches via `inotify` and also polls at `--poll`; on other
platforms it polls at `--poll`.

Runs execute one at a time, oldest first by payload `queuedAt` (RFC
3339), falling back to file modification time and filename. The queue
file stays intact in `<bugs>/prompts/`.

Every `--heartbeat` interval and on startup, the loop atomically
rewrites `<bugs>/.prompt-loop.json` with `pid`, `startedAt`, `workspace`
and `lastScan`. A companion server reads `lastScan` to tell whether the
loop is running.

## 2. Validation and failure records

Every queue file is untrusted input. Validation runs in two stages:

1. **Before a report folder is confirmed.** The filename must match
   `^[0-9]{8}-[a-z0-9-]+\.json$` and be a regular file inside
   `<bugs>/prompts/` with no symlink escape. The JSON must parse,
   `report` must match `^[0-9]{8}-[0-9]{4}__[A-Za-z0-9_-]+$`, and
   `<bugs>/<report>/report.md` must exist as a regular file. Any
   failure writes `<base>.failed.json` beside the queue file in
   `<bugs>/prompts/` and runs nothing.
2. **After a report folder is confirmed.** If `<bugs>/<report>/prompt-run.json`
   already exists, the queue file is skipped (idempotence). Otherwise
   the loop writes `prompt-run.json` as `queued`, validates `version`
   (`1`), `feature` (`existing`, `new` or `none`), and `systemPrompt`
   (against `<worktree>/system-prompts/*.md`, excluding `README.md`),
   and checks the worktree's env pair file when present. Any failure
   ends `prompt-run.json` as `failed` with `reason` and runs nothing.

## 3. Worktree resolution and agent execution

When `.repo-tools-features.json` is present in `--workspace`, the loop
reads `spec`, `featuresDir`, `envFile`, `envNumber` and `envName` from
it; otherwise it defaults to `plan`, `docs/features`, `.envrc.local`,
`FEATURE_NO` and `FEATURE_NAME`.

- `{"existing": "<nnn>-<name>"}` runs in the worktree that has branch
  `<nnn>-<name>` checked out, after confirming the tree's env pair file
  agrees when present. If no worktree holds that branch, it falls back
  to the spec tree and records `fallback` in `prompt-run.json`.
- `{"new": "<name>"}` checks `systemPrompt` first, runs
  `repo-tools features new <name>` in the spec tree, and runs the agent
  in the spec tree with the reserved directory named in the prompt.
- `{"none": {}}` runs in the spec tree.

The loop reads `system-prompts/<systemPrompt>.md` from the resolved
checkout — never from the report — and invokes the agent with argv as a
list (never through a shell):

```sh
claude -p --append-system-prompt <systemPromptContent> <promptLine>
```

On start, `prompt-run.json` moves to `running` with `worktree`,
`branch`, `pid` and `startedAt`. On exit, the agent's reply is written
to `prompt-output.md` and `prompt-run.json` moves to `done` or `failed`
with `exitCode` and `endedAt`.
