// Package promptloop is the prompt-loop subcommand: a host-side watcher that
// reads queued feedback prompts from <bugs>/prompts/, validates every field,
// chooses the git worktree for the named feature, runs the coding agent
// non-interactively, and writes the run record and output back into the
// report's folder.
//
//	repo-tools prompt-loop --bugs .bugreports --workspace .
//	repo-tools prompt-loop --bugs .bugreports --workspace . --once
//
// Every queue file is untrusted input. Validation happens in two stages:
//
//   - Before a valid report folder with report.md is confirmed (bad queue
//     filename, symlink escape, malformed JSON, invalid report name, or
//     missing report.md), the loop writes <base>.failed.json beside the
//     queue file in <bugs>/prompts/ and runs nothing.
//   - Once a valid report folder is confirmed and no prompt-run.json exists
//     yet, the loop writes prompt-run.json as queued, validates version,
//     feature and systemPrompt, resolves the worktree, and runs the agent
//     or ends prompt-run.json as failed.
//
// One run executes at a time, oldest first by payload queuedAt (falling back
// to file mtime and filename). The queue file stays intact in <bugs>/prompts/.
// Presence of prompt-run.json (or a .failed.json sidecar) guarantees
// idempotence across restarts.
//
// Every --heartbeat interval (default 30s) and on startup, the loop rewrites
// <bugs>/.prompt-loop.json atomically so the server knows the loop is fresh.
package promptloop

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/wxio/repo-tools/internal/exitcode"
)

const (
	// promptsSubdir is the flat queue directory under --bugs.
	promptsSubdir = "prompts"

	// heartbeatFile is the liveness file rewritten under --bugs.
	heartbeatFile = ".prompt-loop.json"

	// reportFile is the required Markdown file inside a report folder.
	reportFile = "report.md"

	// runRecordFile is the run state file written inside a report folder.
	runRecordFile = "prompt-run.json"

	// runOutputFile is the agent's final output written inside a report folder.
	runOutputFile = "prompt-output.md"

	// defaultPoll is the fallback scan interval.
	defaultPoll = 2 * time.Second

	// defaultHeartbeat is how often .prompt-loop.json is rewritten.
	defaultHeartbeat = 30 * time.Second

	// exitFailed says the loop itself could not start.
	exitFailed exitcode.Code = 2
)

// PromptLoopCmd is the command line of prompt-loop.
type PromptLoopCmd struct {
	Bugs      string        `opts:"name=bugs" help:"the reports directory holding prompts/ and .prompt-loop.json"`
	Workspace string        `opts:"name=workspace" help:"a worktree directory inside the target git repository"`
	Agent     string        `opts:"name=agent" help:"the coding agent binary to run"`
	Once      bool          `opts:"name=once" help:"process the current queue once and exit"`
	Poll      time.Duration `opts:"name=poll" help:"poll fallback interval"`
	Heartbeat time.Duration `opts:"name=heartbeat,short=t" help:"heartbeat rewrite interval"`

	out        io.Writer
	errOut     io.Writer
	now        func() time.Time
	runAgent   AgentRunner
	runNewFeat NewFeatureRunner
}

// NewPromptLoopCmd returns the command line of prompt-loop with defaults set.
func NewPromptLoopCmd() *PromptLoopCmd {
	return &PromptLoopCmd{
		Bugs:      ".bugreports",
		Workspace: ".",
		Agent:     "claude",
		Poll:      defaultPoll,
		Heartbeat: defaultHeartbeat,
		out:       os.Stdout,
		errOut:    os.Stderr,
		now:       time.Now,
		runAgent:  execAgent,
	}
}

// heartbeatRecord is the JSON written to <bugs>/.prompt-loop.json.
type heartbeatRecord struct {
	PID       int    `json:"pid"`
	StartedAt string `json:"startedAt"`
	Workspace string `json:"workspace"`
	LastScan  string `json:"lastScan"`
}

// Run starts the prompt loop and blocks until interrupted (or until one pass
// completes when --once is set).
func (c *PromptLoopCmd) Run() error {
	var (
		ctx  context.Context
		stop context.CancelFunc
		err  error
	)
	ctx, stop = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err = c.RunContext(ctx); err != nil {
		fmt.Fprintf(c.errWriter(), "prompt-loop: %v\n", err)
		return exitFailed
	}
	return nil
}

// RunContext runs the prompt loop until ctx is cancelled (or once when
// c.Once is true).
func (c *PromptLoopCmd) RunContext(ctx context.Context) error {
	var (
		bugsAbs      string
		workspaceAbs string
		promptsDir   string
		startedAt    time.Time
		watcher      dirWatcher
		pollTick     *time.Ticker
		hbTick       *time.Ticker
		err          error
	)
	if strings.TrimSpace(c.Bugs) == "" {
		return fmt.Errorf("--bugs is required")
	}
	if strings.TrimSpace(c.Workspace) == "" {
		return fmt.Errorf("--workspace is required")
	}
	if strings.TrimSpace(c.Agent) == "" {
		c.Agent = "claude"
	}
	if c.Poll <= 0 {
		c.Poll = defaultPoll
	}
	if c.Heartbeat <= 0 {
		c.Heartbeat = defaultHeartbeat
	}
	if bugsAbs, err = filepath.Abs(c.Bugs); err != nil {
		return fmt.Errorf("resolving --bugs: %w", err)
	}
	if workspaceAbs, err = filepath.Abs(c.Workspace); err != nil {
		return fmt.Errorf("resolving --workspace: %w", err)
	}
	promptsDir = filepath.Join(bugsAbs, promptsSubdir)
	if err = os.MkdirAll(promptsDir, 0o755); err != nil {
		return fmt.Errorf("creating queue directory %s: %w", promptsDir, err)
	}
	startedAt = c.clock().UTC()
	if err = c.writeHeartbeat(bugsAbs, workspaceAbs, startedAt); err != nil {
		return fmt.Errorf("writing heartbeat: %w", err)
	}
	if err = c.drainQueue(ctx, bugsAbs, workspaceAbs, startedAt); err != nil {
		return err
	}
	if c.Once {
		return nil
	}
	if watcher, err = startDirWatcher(promptsDir); err != nil {
		fmt.Fprintf(c.errWriter(), "prompt-loop: watch unavailable, falling back to polling: %v\n", err)
	} else {
		defer watcher.Close()
	}
	pollTick = time.NewTicker(c.Poll)
	defer pollTick.Stop()
	hbTick = time.NewTicker(c.Heartbeat)
	defer hbTick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-hbTick.C:
			if err = c.writeHeartbeat(bugsAbs, workspaceAbs, startedAt); err != nil {
				fmt.Fprintf(c.errWriter(), "prompt-loop: heartbeat error: %v\n", err)
			}
		case <-pollTick.C:
			if err = c.drainQueue(ctx, bugsAbs, workspaceAbs, startedAt); err != nil {
				fmt.Fprintf(c.errWriter(), "prompt-loop: scan error: %v\n", err)
			}
		case <-watcherEvents(watcher):
			if err = c.drainQueue(ctx, bugsAbs, workspaceAbs, startedAt); err != nil {
				fmt.Fprintf(c.errWriter(), "prompt-loop: scan error: %v\n", err)
			}
		}
	}
}

// drainQueue processes all currently ready queue items one at a time, oldest
// first, re-scanning after each item so newly arrived older items are ordered
// fairly and heartbeat stays fresh.
func (c *PromptLoopCmd) drainQueue(ctx context.Context, bugsAbs, workspaceAbs string, startedAt time.Time) error {
	var (
		items []queueItem
		err   error
	)
	for {
		if ctx.Err() != nil {
			return nil
		}
		if err = c.writeHeartbeat(bugsAbs, workspaceAbs, startedAt); err != nil {
			return fmt.Errorf("writing heartbeat: %w", err)
		}
		if items, err = scanQueue(filepath.Join(bugsAbs, promptsSubdir)); err != nil {
			return fmt.Errorf("scanning queue: %w", err)
		}
		var processed = false
		for _, item := range items {
			if ctx.Err() != nil {
				return nil
			}
			var took = c.processItem(ctx, bugsAbs, workspaceAbs, item)
			if took {
				processed = true
				break
			}
		}
		if !processed {
			return nil
		}
	}
}

// processItem validates and executes one queue item. It returns true when the
// item was handled (either failed with a sidecar/run record, or executed), and
// false when the item was skipped because it was already processed.
func (c *PromptLoopCmd) processItem(ctx context.Context, bugsAbs, workspaceAbs string, item queueItem) bool {
	var (
		promptsDir   = filepath.Join(bugsAbs, promptsSubdir)
		queueRel     = shownQueuePath(workspaceAbs, bugsAbs, item.name)
		payload      queuePayload
		reportDir    string
		runPath      string
		rec          runRecord
		target       resolvedTarget
		sysPromptTxt string
		promptText   string
		res          AgentResult
		code         int
		err          error
	)
	if payload, reportDir, err = validateQueueHead(bugsAbs, promptsDir, item); err != nil {
		if writeErr := writeFailedSidecar(promptsDir, item.name, queueRel, err.Error(), c.clock()); writeErr != nil {
			fmt.Fprintf(c.errWriter(), "prompt-loop: writing failed sidecar for %s: %v\n", item.name, writeErr)
			return false
		}
		fmt.Fprintf(c.outWriter(), "prompt-loop: refused %s: %v\n", item.name, err)
		return true
	}
	runPath = filepath.Join(reportDir, runRecordFile)
	if _, err = os.Stat(runPath); err == nil {
		// Already taken or completed; idempotent skip.
		return false
	}
	rec = runRecord{
		State:     "queued",
		QueueFile: queueRel,
		Report:    payload.Report,
		QueuedAt:  formatTime(c.clock()),
	}
	if err = writeJSONAtomic(runPath, rec); err != nil {
		fmt.Fprintf(c.errWriter(), "prompt-loop: writing queued record for %s: %v\n", payload.Report, err)
		return false
	}
	if err = validatePayloadBody(&payload); err != nil {
		c.failRun(runPath, &rec, err.Error(), nil)
		return true
	}
	if target, sysPromptTxt, err = c.resolveTargetAndPrompt(ctx, workspaceAbs, payload.Feature, payload.SystemPrompt); err != nil {
		c.failRun(runPath, &rec, err.Error(), nil)
		return true
	}
	promptText = composePrompt(payload.Type, reportPromptPath(target.worktree, reportDir), target)
	rec.Feature = target.feature
	rec.SystemPrompt = payload.SystemPrompt
	rec.Worktree = target.worktree
	rec.Branch = target.branch
	rec.Fallback = target.fallback
	rec.State = "running"
	rec.StartedAt = formatTime(c.clock())
	if err = writeJSONAtomic(runPath, rec); err != nil {
		fmt.Fprintf(c.errWriter(), "prompt-loop: writing running record for %s: %v\n", payload.Report, err)
		return true
	}
	fmt.Fprintf(c.outWriter(), "prompt-loop: running %s in %s (%s)\n", payload.Report, target.worktree, target.branch)

	res = c.agentRunner()(ctx, AgentRequest{
		Binary:       c.Agent,
		Worktree:     target.worktree,
		SystemPrompt: sysPromptTxt,
		PromptLine:   promptText,
		OnStart: func(pid int) {
			rec.PID = pid
			if writeErr := writeJSONAtomic(runPath, rec); writeErr != nil {
				fmt.Fprintf(c.errWriter(), "prompt-loop: updating pid in %s: %v\n", runPath, writeErr)
			}
		},
	})

	if writeErr := writeFileAtomic(filepath.Join(reportDir, runOutputFile), []byte(formatAgentOutput(res))); writeErr != nil {
		fmt.Fprintf(c.errWriter(), "prompt-loop: writing %s: %v\n", runOutputFile, writeErr)
	}
	code = res.ExitCode
	rec.ExitCode = &code
	rec.EndedAt = formatTime(c.clock())
	if res.Err != nil || res.ExitCode != 0 {
		rec.State = "failed"
		rec.Reason = failureReason(res)
		if writeErr := writeJSONAtomic(runPath, rec); writeErr != nil {
			fmt.Fprintf(c.errWriter(), "prompt-loop: writing failed record for %s: %v\n", payload.Report, writeErr)
		}
		fmt.Fprintf(c.outWriter(), "prompt-loop: failed %s (exit %d): %s\n", payload.Report, res.ExitCode, rec.Reason)
		return true
	}
	rec.State = "done"
	if writeErr := writeJSONAtomic(runPath, rec); writeErr != nil {
		fmt.Fprintf(c.errWriter(), "prompt-loop: writing done record for %s: %v\n", payload.Report, writeErr)
	}
	fmt.Fprintf(c.outWriter(), "prompt-loop: done %s\n", payload.Report)
	return true
}

func (c *PromptLoopCmd) failRun(runPath string, rec *runRecord, reason string, exitCode *int) {
	rec.State = "failed"
	rec.Reason = reason
	rec.ExitCode = exitCode
	rec.EndedAt = formatTime(c.clock())
	if err := writeJSONAtomic(runPath, rec); err != nil {
		fmt.Fprintf(c.errWriter(), "prompt-loop: writing failed record %s: %v\n", runPath, err)
	}
	fmt.Fprintf(c.outWriter(), "prompt-loop: failed %s: %s\n", rec.Report, reason)
}

func (c *PromptLoopCmd) writeHeartbeat(bugsAbs, workspaceAbs string, startedAt time.Time) error {
	var rec = heartbeatRecord{
		PID:       os.Getpid(),
		StartedAt: formatTime(startedAt),
		Workspace: workspaceAbs,
		LastScan:  formatTime(c.clock()),
	}
	return writeJSONAtomic(filepath.Join(bugsAbs, heartbeatFile), rec)
}

func (c *PromptLoopCmd) outWriter() io.Writer {
	if c.out != nil {
		return c.out
	}
	return os.Stdout
}

func (c *PromptLoopCmd) errWriter() io.Writer {
	if c.errOut != nil {
		return c.errOut
	}
	return os.Stderr
}

func (c *PromptLoopCmd) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *PromptLoopCmd) agentRunner() AgentRunner {
	if c.runAgent != nil {
		return c.runAgent
	}
	return execAgent
}

func (c *PromptLoopCmd) newFeatureRunner() NewFeatureRunner {
	if c.runNewFeat != nil {
		return c.runNewFeat
	}
	return execNewFeature
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func writeJSONAtomic(path string, v any) error {
	var (
		data []byte
		err  error
	)
	if data, err = json.MarshalIndent(v, "", "  "); err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}

func writeFileAtomic(path string, data []byte) error {
	var (
		dir     = filepath.Dir(path)
		f       *os.File
		tmpPath string
		err     error
	)
	if f, err = os.CreateTemp(dir, ".tmp-*"); err != nil {
		return err
	}
	tmpPath = f.Name()
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()
	if err = f.Chmod(0o644); err != nil {
		_ = f.Close()
		return err
	}
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmpPath, path); err != nil {
		return err
	}
	tmpPath = ""
	return nil
}

// dirWatcher signals when a directory changes.
type dirWatcher interface {
	Events() <-chan struct{}
	Close() error
}

func watcherEvents(w dirWatcher) <-chan struct{} {
	if w == nil {
		return nil
	}
	return w.Events()
}
