# 002 — people modify - when using `repo-tools features attach <name>` the branch it cre

- **When:** 2026-11-27 12:05:43 AEDT
- **Branch:** `main`  ·  **HEAD:** `e2b2125`
- **Model:** `claude-opus-5`
- **Wall clock:** 9m 3s
- **Tokens:** 41,346 output  ·  ~152,661 peak context
- **Agents:** 0
- **Session:** `9287e5d4-823e-4dc2-9cdb-1af3dadbf673`

## Phases

| #   | Phase       | Duration  | Assistant steps | Tool calls | Output tokens |
|-----|-------------|----------:|----------------:|-----------:|--------------:|
| 1   | Executing   | 10s       | 3               | 4          | 692           |
| 2   | Researching | 36s       | 5               | 10         | 1,678         |
| 3   | Executing   | 22s       | 1               | 2          | 1,522         |
| 4   | Researching | 3s        | 1               | 3          | 1,478         |
| 5   | Executing   | 4s        | 1               | 2          | 282           |
| 6   | Researching | 21s       | 1               | 1          | 76            |
| 7   | Executing   | 38s       | 1               | 2          | 1,690         |
| 8   | Editing     | 2m 22s    | 22              | 22         | 14,659        |
| 9   | Executing   | 24s       | 3               | 3          | 809           |
| 10  | Editing     | 33s       | 6               | 6          | 2,809         |
| 11  | Executing   | 16s       | 4               | 5          | 881           |
| 12  | Researching | 8s        | 1               | 2          | 441           |
| 13  | Editing     | 6s        | 2               | 2          | 976           |
| 14  | Executing   | 3s        | 1               | 1          | 158           |
| 15  | Researching | 3s        | 1               | 1          | 131           |
| 16  | Editing     | 24s       | 5               | 5          | 2,522         |
| 17  | Executing   | 10s       | 2               | 3          | 463           |
| 18  | Editing     | 16s       | 5               | 5          | 1,753         |
| 19  | Executing   | 14s       | 1               | 1          | 113           |
| 20  | Editing     | 5s        | 2               | 2          | 1,811         |
| 21  | Executing   | 19s       | 4               | 4          | 1,265         |
| 22  | Editing     | 5s        | 2               | 2          | 502           |
| 23  | Executing   | 1m 1s     | 6               | 7          | 1,590         |
| 24  | Editing     | 13s       | 1               | 1          | 1,598         |
| 25  | Thinking    | 0s        | 1               | 0          | 1,447         |
|     | **Total**   | **9m 3s** | **82**          | **96**     | **41,346**    |

## Prompt

```
people modify - when using `repo-tools features attach <name>` the branch it create should contain the feature number ie <nnn>-<name>
```

## What was done

**Files written/edited this turn:**

- `features/resolve.go`
- `features/attach.go`
- `features/new.go`
- `features/refresh.go`
- `features/merge.go`
- `features/help.go`
- `features/complete.go`
- `features/features_test.go`
- `docs/features.md`
- `/home/garym/devel/sheafdb-workspace/sheafdb-plan/AGENTS.md`
- `/home/garym/devel/sheafdb-workspace/AGENTS.md`
- `/home/garym/devel/sheafdb-workspace/sheafdb-plan/docs/devtools/workflow.md`
- `/home/garym/devel/sheafdb-workspace/sheafdb-plan/docs/devtools/feature-tasks.md`
- `/home/garym/devel/sheafdb-workspace/sheafdb-plan/docs/devtools/merging-branches.md`
- `/home/garym/devel/sheafdb-workspace/sheafdb-plan/docs/architecture/workflow.md`
- `/home/garym/devel/sheafdb-workspace/sheafdb-plan/.claude/skills/merge-features/SKILL.md`
- `/home/garym/devel/sheafdb-workspace/sheafdb-plan/.envrc.local.example`
- `/home/garym/devel/sheafdb-workspace/sheafdb-plan/.prompts/output/20261127-1205__plan__attach-branch-carries-number.md`

**Commands run:**

- `ls /home/garym/devel/ 2>/dev/null; echo ---; ls /home/garym/devel/sheafdb-workspace/`
- `which repo-tools; readlink -f $(which repo-tools) 2>/dev/null`
- `cd /home/garym/devel/sheafdb-workspace/tools && git remote -v && git branch --show-current && git st`
- `cd /home/garym/devel/sheafdb-workspace/tools && ls features/ && wc -l features/*.go`
- `cd /home/garym/devel/sheafdb-workspace/tools && sed -n 1,400p features/git.go | grep -n "EnvName\|En`
- `cat .repo-tools-features.json; echo ---; ls web/regression/scenarios | head -40; echo ---; grep -rn `
- `cd /home/garym/devel/sheafdb-workspace/tools && ls docs && grep -rln "features attach\|feature branc`
- `git branch -a | head -40; echo ---; git worktree list`
- `cd /home/garym/devel/sheafdb-workspace/tools && go build ./... && go vet ./features/ && go test ./fe`
- `cd /home/garym/devel/sheafdb-workspace/tools && go build -o /tmp/repo-tools-numbered . && /tmp/repo-`
- `/tmp/repo-tools-numbered features attach 73 --dry-run; echo "exit=$?"; echo ---; /tmp/repo-tools-num`
- `cd /home/garym/devel/sheafdb-workspace/tools && md-table-fmt docs/features.md && git grep -n -i -E '`
- `cd /home/garym/devel/sheafdb-workspace/tools && go run . md-table-fmt docs/features.md; echo "---fmt`
- `cd /home/garym/devel/sheafdb-workspace/tools && git diff --stat && go run . md-table-fmt -n $(git ls`
- `cd /home/garym/devel/sheafdb-workspace && grep -rn "names its branch\|branch, not the tree's name\|t`
- `grep -rln "features attach" docs .envrc* 2>/dev/null`
- `grep -n "<name>\|attach\|branch" docs/devtools/workflow.md | sed -n 1,60p`
- `sed -n 20,60p docs/devtools/merging-branches.md; echo "=== arch ==="; sed -n 20,45p docs/architectur`
- `grep -n "<name>\|attach\|branch <" docs/devtools/feature-tasks.md | sed -n 1,60p`
- `sed -n 190,250p docs/devtools/feature-tasks.md; echo "=== 280-300 ==="; sed -n 282,300p docs/devtool`
- … and 12 more

**Worktree status after turn:**

```
 M docs/features.md
 M features/attach.go
 M features/complete.go
 M features/features_test.go
 M features/help.go
 M features/merge.go
 M features/new.go
 M features/refresh.go
 M features/resolve.go
```

**Summary:**

# attach names the branch `<nnn>-<name>`

`repo-tools features attach` now makes the branch `073-filter-rowcol-nodes`, not `filter-rowcol-nodes`. Dry run on this repository:

```
would: git -C .../sheafdb-plan branch 073-filter-rowcol-nodes plan
would: git -C .../sheafdb-beta switch -q 073-filter-rowcol-nodes
would: write export FEATURE_NO=073 and export FEATURE_NAME=filter-rowcol-nodes
features attach: 073-filter-rowcol-nodes is on .../sheafdb-beta ...
  tmux new -s 073-filter-rowcol-nodes -c .../sheafdb-beta
```

**The pair and the scenario keep the name alone.** `FEATURE_NO=073` and `FEATURE_NAME=filter-rowcol-nodes` stay two values, and the scenario file stays `web/regression/scenarios/<name>.json`. The engine strips the number from the branch before it reads either, so `refresh`'s pair check and `merge`'s scenario refusal both still match. Without that, every new branch would have reported `scenario: todo` for a file `new` wrote under another name.

## What changed in `wxio/repo-tools`

| file                   | the change                                                      |
|------------------------|-----------------------------------------------------------------|
| `features/resolve.go`  | `resolved.branch`, the new `featureName(branch)`, scenario path |
| `features/attach.go`   | the branch is `r.branch`; the fallback to an older branch       |
| `features/new.go`      | the "branch exists" refusal names `<nnn>-<name>`                |
| `features/refresh.go`  | the pair check and the todo line strip the number               |
| `features/merge.go`    | the scenario refusal names the scenario, not the branch         |
| `features/complete.go` | `attach <tab>` also lists the whole `<nnn>-<name>`              |
| `features/help.go`     | the attach block's git                                          |
| `docs/features.md`     | section 3, the gotchas, the example, a 2026-11-27 experience    |

`attach` takes the name, the number, **or** the whole `<nnn>-<name>`. `git branch` is now the roadmap: the numbers order the open work.

**A branch made before this still works.** A branch with no `<nnn>-` prefix is its own feature name, so `refresh`, `merge`, `verify` and `land` take `uireg-own-repo` and `filter-sheaf` as they always did. `attach uireg-own-repo` finds that branch and does not make `072-uireg-own-repo` beside it. Checked against this workspace: it answered "uireg-own-repo is attached to .../sheafdb-alpha already".

Five tests cover it: the resolve table with the branch column, `featureName`, the attach dry run, the older-branch fallback, and the pair check under a number. `go build ./... && go vet ./... && go test ./features/` is green.

## What changed here

- `AGENTS.md`, "A feature directory names its branch": the branch is `<nnn>-<name>`, and an older `<name>` branch stays as it is.
- The workspace `AGENTS.md`, "An implementation tree holds one feature at a time": the same sentence.
- `docs/devtools/workflow.md`, `merging-branches.md`, `feature-tasks.md`, `docs/architecture/workflow.md`: the attach step, the finish arguments, the tag, the completion, the refresh refusal.
- The `merge-features` and `regression-scenario` skills: `scenario: todo <name>`, not `<branch>`.
- `.envrc.local.example`: the pair joins into the branch.

`task agents:size` and `task docs:compass` are green.

## The one next action

The `repo-tools` on `PATH` is the one the flake pins, so it is still the old binary. After the `tools` change is committed and pushed, run `nix flake update repo-tools` here, then `direnv reload`.

Nothing is staged in either repository. The work is in both working trees: nine files in `tools`, eight here.

20261127 - 12:05 **Next**: say "commit" in `tools`, then push, then `nix flake update repo-tools` here and "commit" for the docs.
