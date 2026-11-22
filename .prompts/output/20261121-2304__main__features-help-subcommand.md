`repo-tools features help` is in the working tree: a subcommand that
prints the git commands under each feature subcommand, as pseudo
code, in the generic role names of the config (the trunk, the spec
branch, the implementation trees, the merge tree).

The changes:

- `features/help.go` — new: `HelpCmd` and the help text.
- `main.go` — the registration, after `finish`.
- `features/features.go` — the package comment and the bare loop gain
  the help line.
- `features/features_test.go` — `TestHelpPrintsTheGit`: every
  subcommand heads a block; the engine's git commands appear
  (`pull --ff-only`, `merge --no-ff --no-commit`, `push --atomic`,
  `branch -d`, …); no line past 80 columns. The bare-loop test now
  expects the help line.
- `docs/features.md` — the TL;DR line and the table row.

Proved: `go run . features help` prints the page; `go test ./...`,
`go vet ./...` and `gofmt -l .` are clean; the consumer-name grep
reports nothing.

Nothing is staged. The checkout is on `main`; say the word if the
change should move to a branch before its commit.

20261121 - 23:04 **Next**: say "commit" to land the help subcommand.
