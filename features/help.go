package features

import (
	"fmt"
	"io"
	"os"
)

// helpText is what features help prints: the git commands under each
// subcommand, as pseudo code. The role names come from the config:
// the trunk, the spec branch, the implementation trees, the merge
// tree. The bare command prints the loop; this one prints the git
// under it.
const helpText = `The git under each subcommand, as pseudo code.

The role names come from ` + ConfigName + ` at the repository root:
the trunk, the spec branch, the implementation trees and the merge
tree. "git -C <dir>" says in which tree a command runs. Every mutating
subcommand takes --dry-run: the would: lines, the refusal checks, and
no change.

new <name> — reserve the next number, in the spec tree

  git -C <spec tree> pull --ff-only origin <spec>
  # write the feature stub, the readme row and the todo scenario
  git -C <spec tree> add <those paths>
  git -C <spec tree> commit -m "features/<nnn>-<name>: reserve the number"
  git -C <spec tree> push origin <spec>
  # a refused push: git reset --keep HEAD~1, then run new again

attach <name|nnn> [tree] — place the feature on a tree

  # resolve the feature on the spec branch; take the named tree, or
  # the first free implementation tree (free: on its own branch, clean)
  git branch <nnn>-<name> <spec>   # only when the branch is missing;
                                   # a fix-<descr> starts at the trunk
  git -C <tree> switch <nnn>-<name>
  # the branch is the feature directory's name, so the number travels
  # rewrite the env pair in the tree's env file; print the tmux line

scenario <name> — a todo scenario, in the current tree

  # no git: write the scenario file from the configured template,
  # unless it exists

refresh — bring the trunk in, in the attached tree

  # refuse: detached, or on the trunk; the env pair names another
  # feature; a tracked file has changes
  git merge --no-edit <trunk>   # the local trunk; no fetch
  #   a conflict: git diff --name-only --diff-filter=U, listed, stop
  <the branch gate commands, in order>
  # dry run: git merge-tree --write-tree <trunk> <branch>
  #   it names the conflicts and touches no tree

merge <branch> — the first finish stage, in the merge tree

  git merge-base --is-ancestor <trunk> <branch>   # else: refresh first
  git rev-list <trunk>..<branch>                  # empty: nothing new
  git worktree prune
  git -C <merge tree> merge --abort         # a half-done merge
  git -C <merge tree> reset --hard <trunk>  # or: git worktree add --detach
  git -C <merge tree> merge --no-ff --no-commit <branch>
  #   a conflict: abort; fix it on the branch, never here
  git -C <merge tree> commit -F - < <the message file>
  # record the branch and merged=<sha> in
  # <git common dir>/feature-merge/state

verify [branch] — the second stage, in the merge tree

  git -C <merge tree> rev-parse HEAD    # must equal the recorded merge
  <the verify commands, in order>
  # green: append verified= to the state file; no branch moves

land <branch> — the third stage; the trunk moves

  git -C <merge tree> rev-parse HEAD HEAD^1 HEAD^2
  # the merge, the trunk's tip and the branch's tip, all unchanged
  git -C <trunk tree> merge --ff-only <merged sha>
  git tag <the merge tag> <merged sha>
  git push --atomic origin <trunk> refs/tags/<the merge tag>
  #   a refused push keeps both; the last line gives the later push
  git -C <holder tree> switch <its role branch>   # park; drop the pair
  git branch -d <branch>
  # remove the state file and the message file

finish <branch> — the three stages in order

  merge, verify, land, stopping at the first refusal
  # --no-scenario and --message-file go to the merge stage
`

// HelpCmd is the command line of features help.
type HelpCmd struct {
	out io.Writer
}

// NewHelpCmd returns the command line of features help.
func NewHelpCmd() *HelpCmd {
	return &HelpCmd{
		out: os.Stdout,
	}
}

// Run prints the git commands under each subcommand.
func (c *HelpCmd) Run() error {
	fmt.Fprint(c.out, helpText)
	return nil
}
