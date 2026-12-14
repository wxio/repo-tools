package promptloop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const systemPromptsDirName = "system-prompts"

// AgentRequest holds the validated parameters for one coding agent invocation.
type AgentRequest struct {
	Binary       string
	Worktree     string
	SystemPrompt string
	PromptLine   string
	OnStart      func(pid int)
}

// AgentResult holds the captured outcome of one coding agent invocation.
type AgentResult struct {
	Output   string
	Stderr   string
	ExitCode int
	Err      error
}

// AgentRunner executes one coding agent run.
type AgentRunner func(ctx context.Context, req AgentRequest) AgentResult

// loadSystemPrompt verifies name against the actual listing of
// <worktree>/system-prompts/*.md (excluding README.md and dotfiles) and reads
// its content from the checkout.
func loadSystemPrompt(worktree, name string) (string, error) {
	var (
		dir     = filepath.Join(worktree, systemPromptsDirName)
		entries []os.DirEntry
		found   string
		full    string
		info    os.FileInfo
		data    []byte
		err     error
	)
	if entries, err = os.ReadDir(dir); err != nil {
		return "", fmt.Errorf("reading %s in %s: %w", systemPromptsDirName, worktree, err)
	}
	for _, e := range entries {
		var (
			en   = e.Name()
			stem string
		)
		if e.IsDir() || strings.HasPrefix(en, ".") || !strings.HasSuffix(en, ".md") {
			continue
		}
		if strings.EqualFold(en, "README.md") {
			continue
		}
		stem = strings.TrimSuffix(en, ".md")
		if stem == name {
			found = en
			break
		}
	}
	if found == "" {
		return "", fmt.Errorf("system prompt %q not found in %s", name, dir)
	}
	full = filepath.Join(dir, found)
	if info, err = os.Lstat(full); err != nil {
		return "", fmt.Errorf("stat system prompt %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("system prompt %q is not a regular file", name)
	}
	if err = verifyContained(dir, full); err != nil {
		return "", fmt.Errorf("system prompt %q escapes %s: %w", name, systemPromptsDirName, err)
	}
	if data, err = os.ReadFile(full); err != nil {
		return "", fmt.Errorf("reading system prompt %q: %w", name, err)
	}
	return string(data), nil
}

// promptLine composes the user prompt sentence matching the feedback dialog's
// "copy as prompt" wording for each feedback type.
func promptLine(feedbackType, reportPath string) string {
	switch feedbackType {
	case "bug":
		return fmt.Sprintf("Fix the bug in %s.", reportPath)
	case "feature request":
		return fmt.Sprintf("Write a PRD for the feature in %s.", reportPath)
	case "improvement":
		return fmt.Sprintf("Improve what %s describes.", reportPath)
	case "wording":
		return fmt.Sprintf("Fix the wording in %s.", reportPath)
	case "question":
		return fmt.Sprintf("Answer the question in %s.", reportPath)
	default:
		return fmt.Sprintf("Read the feedback in %s.", reportPath)
	}
}

// composePrompt builds the user prompt handed to the agent. When a new feature
// was reserved (or when an existing feature fell back to the spec tree), it
// names the target feature directory explicitly.
func composePrompt(feedbackType, reportPath string, target resolvedTarget) string {
	var base = promptLine(feedbackType, reportPath)
	if target.isNew && target.feature != "" {
		return fmt.Sprintf("%s Use feature directory %s/%s.", base, target.featuresDir, target.feature)
	}
	if target.fallback != "" && target.feature != "" {
		return fmt.Sprintf("%s Feature directory: %s/%s.", base, target.featuresDir, target.feature)
	}
	return base
}

// reportPromptPath returns report.md relative to worktree when inside it, or
// its slash-normalized absolute path when the reports directory sits outside
// worktree.
func reportPromptPath(worktree, reportDir string) string {
	var (
		full = filepath.Join(reportDir, reportFile)
		rel  string
		err  error
	)
	if rel, err = filepath.Rel(worktree, full); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(full)
}

// execAgent invokes `<binary> -p --append-system-prompt <sysPrompt> <prompt>`
// directly with argv as a slice (never through a shell).
func execAgent(ctx context.Context, req AgentRequest) AgentResult {
	var (
		cmd     = exec.CommandContext(ctx, req.Binary, "-p", "--append-system-prompt", req.SystemPrompt, req.PromptLine)
		stdout  bytes.Buffer
		stderr  bytes.Buffer
		exitErr *exec.ExitError
		err     error
	)
	cmd.Dir = req.Worktree
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		return AgentResult{
			ExitCode: -1,
			Err:      err,
		}
	}
	if req.OnStart != nil && cmd.Process != nil {
		req.OnStart(cmd.Process.Pid)
	}
	if err = cmd.Wait(); err != nil {
		var code = -1
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		}
		return AgentResult{
			Output:   stdout.String(),
			Stderr:   stderr.String(),
			ExitCode: code,
			Err:      err,
		}
	}
	return AgentResult{
		Output:   stdout.String(),
		Stderr:   stderr.String(),
		ExitCode: 0,
	}
}

func formatAgentOutput(res AgentResult) string {
	var (
		out  = res.Output
		errS = strings.TrimSpace(res.Stderr)
	)
	if res.Err == nil && res.ExitCode == 0 {
		return out
	}
	if strings.TrimSpace(out) == "" && errS != "" {
		return errS + "\n"
	}
	if errS != "" {
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		return out + "\n--- stderr ---\n" + errS + "\n"
	}
	return out
}

func failureReason(res AgentResult) string {
	var errS = strings.TrimSpace(res.Stderr)
	if errS != "" {
		if first, _, ok := strings.Cut(errS, "\n"); ok {
			return fmt.Sprintf("agent exited %d: %s", res.ExitCode, strings.TrimSpace(first))
		}
		return fmt.Sprintf("agent exited %d: %s", res.ExitCode, errS)
	}
	if res.Err != nil {
		return res.Err.Error()
	}
	return fmt.Sprintf("agent exited %d", res.ExitCode)
}
