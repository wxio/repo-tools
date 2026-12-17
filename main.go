// Command repo-tools holds the small programs a repository runs on
// itself. Each program is a subcommand, in a package of its own:
//
//	repo-tools md-table-fmt -n $(git ls-files '*.md')
//	repo-tools artifacts --pages pages.txt --out dist/artifacts
//	repo-tools plan-report --dir docs/features --file-match '^plan\.md$'
//	repo-tools prompt-history-record < hook.json
//	repo-tools prompt-history-meta -root /path/to/repo
//	repo-tools prompt-history-guard
//	repo-tools subrepo-guard --forbid acme --exclude .prompts
//	repo-tools notify < hook.json
//	repo-tools tmux attach <session>
//	repo-tools features attach <feature> [tree]
//	repo-tools prompt-loop --bugs .bugreports --workspace .
//
// `repo-tools <subcommand> --help` lists the flags of one subcommand. A
// flag takes one dash or two: `-n` and `--n` are the same flag.
//
// `repo-tools --install` installs the shell completion for the shell in
// $SHELL (bash, zsh or fish). `repo-tools --uninstall` removes it. The
// completion runs this binary by its absolute path, so install it again
// after the binary moves, as it does on each nix build.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/jpillora/opts"
	"github.com/wxio/repo-tools/artifacts"
	"github.com/wxio/repo-tools/features"
	"github.com/wxio/repo-tools/internal/argcomplete"
	"github.com/wxio/repo-tools/internal/exitcode"
	"github.com/wxio/repo-tools/mdtablefmt"
	"github.com/wxio/repo-tools/notify"
	"github.com/wxio/repo-tools/planreport"
	"github.com/wxio/repo-tools/prompthistoryguard"
	"github.com/wxio/repo-tools/prompthistorymeta"
	"github.com/wxio/repo-tools/prompthistoryrecord"
	"github.com/wxio/repo-tools/promptloop"
	"github.com/wxio/repo-tools/subrepoguard"
	"github.com/wxio/repo-tools/tmux"
)

var (
	rootCmd = &struct{}{} // empty root — no top-level flags
	builder = opts.New(rootCmd).
		Name("repo-tools").
		Summary("The small programs a repository runs on itself.").
		EmbedGlobalFlagSet().
		Complete()

	// argCompleters completes the arguments of these subcommands.
	// opts completes an argument as a file name, so main answers first.
	argCompleters = map[string]opts.Completer{
		"tmux attach":       new(tmux.Session),
		"tmux kill-session": new(tmux.Session),
		"features attach":   new(features.AttachArgs),
		"features merge":    new(features.Branch),
		"features verify":   new(features.Branch),
		"features land":     new(features.Branch),
		"features finish":   new(features.Branch),
	}
)

func init() {
	builder.AddCommand(opts.New(mdtablefmt.NewMdTableFmtCmd()).Name("md-table-fmt").
		Summary("Align the tables in Markdown files."))

	builder.AddCommand(opts.New(artifacts.NewArtifactsCmd()).Name("artifacts").
		Summary("Build one stand-alone HTML file per Markdown page, and an index of them."))

	builder.AddCommand(opts.New(planreport.NewPlanReportCmd()).Name("plan-report").
		Summary("Count the open and done tasks of the Markdown files under a directory, per feature."))

	builder.AddCommand(opts.New(prompthistoryrecord.NewPromptHistoryRecordCmd()).Name("prompt-history-record").
		Summary("The Claude Code Stop hook: write a prompt-history entry for the last turn."))

	builder.AddCommand(opts.New(prompthistorymeta.NewPromptHistoryMetaCmd()).Name("prompt-history-meta").
		Summary("Rebuild .prompt-history/meta-info.csv from the entries on disk."))

	builder.AddCommand(opts.New(prompthistoryguard.NewPromptHistoryGuardCmd()).Name("prompt-history-guard").
		Summary("The prek hook: keep .prompts/history/ and .prompt-history/ in commits of their own."))

	builder.AddCommand(opts.New(subrepoguard.NewSubrepoGuardCmd()).Name("subrepo-guard").
		Summary("The prek hook: keep a commit on one side of a subrepo, and a word out of it."))

	builder.AddCommand(opts.New(notify.NewNotifyCmd()).Name("notify").
		Summary("The Claude Code hook: turn the end of a turn into a chat message."))

	builder.AddCommand(opts.New(promptloop.NewPromptLoopCmd()).Name("prompt-loop").
		Summary("Watch a report prompt queue and run a coding agent in the matching worktree."))

	builder.AddCommand(opts.New(features.NewFeaturesCmd()).Name("features").
		Summary("The feature loop over the standing worktrees; bare, it prints the loop.").
		AddCommand(opts.New(features.NewNewCmd()).Name("new").
			Summary("Reserve the next feature number on the spec branch, and push it.")).
		AddCommand(opts.New(features.NewAttachCmd()).Name("attach").
			Summary("Place a feature on a free implementation tree.")).
		AddCommand(opts.New(features.NewScenarioCmd()).Name("scenario").
			Summary("Write a feature's todo scenario in the current tree.")).
		AddCommand(opts.New(features.NewRefreshCmd()).Name("refresh").
			Summary("Merge the trunk into the branch, then run the branch gate.")).
		AddCommand(opts.New(features.NewMergeCmd()).Name("merge").
			Summary("Merge a branch in the merge tree; the first finish stage.")).
		AddCommand(opts.New(features.NewVerifyCmd()).Name("verify").
			Summary("Run the verify checks in the merge tree; the second stage.")).
		AddCommand(opts.New(features.NewLandCmd()).Name("land").
			Summary("Fast-forward the trunk, tag, push, park, delete; the third stage.")).
		AddCommand(opts.New(features.NewFinishCmd()).Name("finish").
			Summary("Merge, verify and land, stopping at the first refusal.")).
		AddCommand(opts.New(features.NewHelpCmd()).Name("help").
			Summary("Print the git commands under each subcommand.")))

	builder.AddCommand(opts.New(&struct{}{}).Name("tmux").
		Summary("Make, attach to or kill a tmux session; <tab> lists the sessions.").
		AddCommand(opts.New(tmux.NewNewCmd()).Name("new").
			Summary("Make a tmux session and attach to it, or switch to it inside tmux.")).
		AddCommand(opts.New(tmux.NewAttachCmd()).Name("attach").
			Summary("Attach to a tmux session, or switch to it inside tmux.")).
		AddCommand(opts.New(tmux.NewKillSessionCmd()).Name("kill-session").
			Summary("Kill a tmux session.")))
}

func main() {
	var (
		cli  opts.ParsedOpts
		code exitcode.Code
		err  error
	)
	if argcomplete.Run(argCompleters) {
		return
	}
	// Parse, not ParseArgsError: opts returns --help and --install as
	// errors of unexported types, and Parse exits 0 on them where main
	// cannot tell them apart.
	cli = builder.Parse()
	if err = cli.Run(); err == nil {
		return
	}
	// The subcommand reported the problem itself. The code is for prek.
	if errors.As(err, &code) {
		os.Exit(int(code))
	}
	fmt.Fprintf(os.Stderr, "%s\nError: %v\n\n", cli.Selected().Help(), err)
	os.Exit(2)
}
