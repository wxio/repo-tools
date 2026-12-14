package promptloop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wxio/repo-tools/features"
)

// TestMain drops GIT_* environment variables so git hooks never interfere
// with scratch fixture repositories.
func TestMain(m *testing.M) {
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") {
			var name, _, _ = strings.Cut(kv, "=")
			os.Unsetenv(name)
		}
	}
	os.Exit(m.Run())
}

type loopFixture struct {
	tmp      string
	planTree string
	implTree string
	bugsDir  string
}

func newLoopFixture(t *testing.T) *loopFixture {
	t.Helper()
	var (
		tmp  = t.TempDir()
		plan = filepath.Join(tmp, "repo-plan")
		impl = filepath.Join(tmp, "repo-alpha")
		bugs = filepath.Join(plan, ".bugreports")
		cfg  = &features.Config{
			Trunk: "main",
			Spec:  "plan",
			Implementation: []string{
				"alpha",
			},
			Merge:          "merge",
			FeaturesDir:    "docs/features",
			FeaturesReadme: "docs/features/README.md",
			ReadmeRow:      "| `{feature}` | reserved |",
			ScenarioFile:   "web/regression/scenarios/{name}.json",
			ScenarioWatch:  "web",
			ScenarioTodo:   "{\"todo\":\"write\"}\n",
			BranchGate: [][]string{
				{"true"},
			},
			Verify: [][]string{
				{"true"},
			},
			MergeTag:  "merged/{branch}-{date}",
			FixPrefix: "fix-",
			EnvFile:   ".envrc.local",
			EnvNumber: "FEATURE_NO",
			EnvName:   "FEATURE_NAME",
		}
		cfgBytes []byte
		err      error
	)
	if err = os.MkdirAll(plan, 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, plan, "init", "-q", "-b", "plan")
	if cfgBytes, err = json.MarshalIndent(cfg, "", "  "); err != nil {
		t.Fatal(err)
	}
	writeT(t, plan, features.ConfigName, string(cfgBytes)+"\n")
	writeT(t, plan, "docs/features/010-existing-attached/frd.md", "# attached\n")
	writeT(t, plan, "docs/features/011-existing-unattached/frd.md", "# unattached\n")
	writeT(t, plan, "docs/features/README.md", "# features\n\n| feature | status |\n|---|---|\n| `010-existing-attached` | reserved |\n| `011-existing-unattached` | reserved |\n")
	writeT(t, plan, "system-prompts/README.md", "# system prompts\n")
	writeT(t, plan, "system-prompts/bug.md", "SYSTEM PROMPT: fix the bug, commit nothing.\n")
	writeT(t, plan, "system-prompts/feature-request.md", "SYSTEM PROMPT: write the FRD, commit nothing.\n")
	writeT(t, plan, "system-prompts/general.md", "SYSTEM PROMPT: handle general feedback.\n")
	gitT(t, plan, "add", ".")
	gitT(t, plan, "commit", "-q", "-m", "init")
	gitT(t, plan, "worktree", "add", "-q", "-b", "010-existing-attached", impl, "plan")
	writeT(t, impl, ".envrc.local", "export FEATURE_NO=010\nexport FEATURE_NAME=existing-attached\n")
	if err = os.MkdirAll(filepath.Join(bugs, "prompts"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &loopFixture{
		tmp:      tmp,
		planTree: plan,
		implTree: impl,
		bugsDir:  bugs,
	}
}

func (f *loopFixture) addReport(t *testing.T, reportName string) string {
	t.Helper()
	var dir = filepath.Join(f.bugsDir, reportName)
	writeT(t, dir, "report.md", "# Feedback\n\nSomething broke.\n")
	return dir
}

func (f *loopFixture) addQueue(t *testing.T, fileName string, content string) string {
	t.Helper()
	var p = filepath.Join(f.bugsDir, "prompts", fileName)
	writeT(t, filepath.Join(f.bugsDir, "prompts"), fileName, content)
	return p
}

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	var (
		cmd = exec.Command("git", args...)
		out []byte
		err error
	)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@example.invalid",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	)
	if out, err = cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeT(t *testing.T, dir, rel, content string) {
	t.Helper()
	var p = filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readJSONT[T any](t *testing.T, path string) T {
	t.Helper()
	var (
		data []byte
		out  T
		err  error
	)
	if data, err = os.ReadFile(path); err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err = json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal %s: %v\n%s", path, err, data)
	}
	return out
}

func newTestCmd(f *loopFixture, runner AgentRunner) *PromptLoopCmd {
	var (
		baseTime = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
		tick     = 0
		mu       sync.Mutex
	)
	return &PromptLoopCmd{
		Bugs:      f.bugsDir,
		Workspace: f.planTree,
		Agent:     "fake-agent",
		Once:      true,
		Poll:      50 * time.Millisecond,
		Heartbeat: 100 * time.Millisecond,
		out:       &bytes.Buffer{},
		errOut:    &bytes.Buffer{},
		now: func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			tick++
			return baseTime.Add(time.Duration(tick) * time.Second)
		},
		runAgent: runner,
	}
}

func TestOrderingOldestFirst(t *testing.T) {
	var (
		f     = newLoopFixture(t)
		order []string
		cmd   *PromptLoopCmd
		err   error
	)
	f.addReport(t, "20261214-0900__first")
	f.addReport(t, "20261214-0901__second")
	f.addReport(t, "20261214-0902__third")
	f.addReport(t, "20261214-0903__fourth")

	// z-newer has an earlier queuedAt than a-older -> z-newer must run first.
	f.addQueue(t, "20261214-z-newer.json", `{
  "version": 1,
  "report": "20261214-0900__first",
  "feature": {"none": {}},
  "systemPrompt": "bug",
  "type": "bug",
  "kind": "prompt",
  "queuedAt": "2026-12-14T08:00:00Z"
}`)
	f.addQueue(t, "20261214-a-older.json", `{
  "version": 1,
  "report": "20261214-0901__second",
  "feature": {"none": {}},
  "systemPrompt": "bug",
  "type": "bug",
  "kind": "prompt",
  "queuedAt": "2026-12-14T09:00:00Z"
}`)
	// Two files without queuedAt, same mtime -> ordered by filename.
	var p3 = f.addQueue(t, "20261214-c-tie.json", `{
  "version": 1,
  "report": "20261214-0903__fourth",
  "feature": {"none": {}},
  "systemPrompt": "bug",
  "type": "bug",
  "kind": "prompt"
}`)
	var p2 = f.addQueue(t, "20261214-b-tie.json", `{
  "version": 1,
  "report": "20261214-0902__third",
  "feature": {"none": {}},
  "systemPrompt": "bug",
  "type": "bug",
  "kind": "prompt"
}`)
	var sameTime = time.Date(2026, 12, 14, 9, 30, 0, 0, time.UTC)
	if err = os.Chtimes(p2, sameTime, sameTime); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(p3, sameTime, sameTime); err != nil {
		t.Fatal(err)
	}
	// Dotfile temp file must be ignored completely.
	f.addQueue(t, ".tmp-writing.json", `{invalid`)

	cmd = newTestCmd(f, func(_ context.Context, req AgentRequest) AgentResult {
		order = append(order, req.PromptLine)
		return AgentResult{
			Output:   "ok\n",
			ExitCode: 0,
		}
	})
	if err = cmd.RunContext(context.Background()); err != nil {
		t.Fatalf("RunContext: %v", err)
	}
	if len(order) != 4 {
		t.Fatalf("expected 4 runs, got %d: %v", len(order), order)
	}
	var want = []string{
		"20261214-0900__first",
		"20261214-0901__second",
		"20261214-0902__third",
		"20261214-0903__fourth",
	}
	for i, w := range want {
		if !strings.Contains(order[i], w) {
			t.Errorf("run %d = %q, want substring %q", i, order[i], w)
		}
	}
	// Dotfile must NOT have produced a sidecar.
	if _, err = os.Stat(filepath.Join(f.bugsDir, "prompts", ".tmp-writing.failed.json")); !os.IsNotExist(err) {
		t.Errorf("dotfile produced a sidecar")
	}
}

func TestValidationPreReportFailuresWriteSidecar(t *testing.T) {
	var (
		f          = newLoopFixture(t)
		agentCalls = 0
		outside    = filepath.Join(f.tmp, "outside.json")
		cmd        *PromptLoopCmd
		err        error
	)
	f.addReport(t, "20261214-1000__valid-report")
	// Directory without report.md
	if err = os.MkdirAll(filepath.Join(f.bugsDir, "20261214-1001__no-md"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Bad queue filename
	f.addQueue(t, "BAD_NAME.json", `{"version":1,"report":"20261214-1000__valid-report"}`)
	// 2. Malformed JSON
	f.addQueue(t, "20261214-malformed.json", `{not json`)
	// 3. Invalid report name (path traversal)
	f.addQueue(t, "20261214-bad-report.json", `{"version":1,"report":"../escape","feature":{"none":{}},"systemPrompt":"bug"}`)
	// 4. Missing report.md
	f.addQueue(t, "20261214-missing-md.json", `{"version":1,"report":"20261214-1001__no-md","feature":{"none":{}},"systemPrompt":"bug"}`)
	// 5. Symlink escape in prompts/
	writeT(t, f.tmp, "outside.json", `{"version":1,"report":"20261214-1000__valid-report","feature":{"none":{}},"systemPrompt":"bug"}`)
	if err = os.Symlink(outside, filepath.Join(f.bugsDir, "prompts", "20261214-symlink.json")); err != nil {
		t.Fatal(err)
	}

	cmd = newTestCmd(f, func(_ context.Context, _ AgentRequest) AgentResult {
		agentCalls++
		return AgentResult{
			ExitCode: 0,
		}
	})
	if err = cmd.RunContext(context.Background()); err != nil {
		t.Fatalf("RunContext: %v", err)
	}
	if agentCalls != 0 {
		t.Fatalf("expected 0 agent calls, got %d", agentCalls)
	}

	var cases = []struct {
		sidecar string
		wantSub string
	}{
		{sidecar: "BAD_NAME.failed.json", wantSub: "queue filename"},
		{sidecar: "20261214-malformed.failed.json", wantSub: "malformed queue JSON"},
		{sidecar: "20261214-bad-report.failed.json", wantSub: "invalid report name"},
		{sidecar: "20261214-missing-md.failed.json", wantSub: "missing report.md"},
		{sidecar: "20261214-symlink.failed.json", wantSub: "not a regular file"},
	}
	for _, tc := range cases {
		var rec = readJSONT[failedSidecar](t, filepath.Join(f.bugsDir, "prompts", tc.sidecar))
		if rec.State != "failed" {
			t.Errorf("%s state = %q, want failed", tc.sidecar, rec.State)
		}
		if !strings.Contains(rec.Reason, tc.wantSub) {
			t.Errorf("%s reason = %q, want substring %q", tc.sidecar, rec.Reason, tc.wantSub)
		}
		if rec.FailedAt == "" || rec.QueueFile == "" {
			t.Errorf("%s missing timestamp or queueFile: %+v", tc.sidecar, rec)
		}
	}

	// Second run must skip all already-failed sidecars (idempotence).
	if err = cmd.RunContext(context.Background()); err != nil {
		t.Fatalf("second RunContext: %v", err)
	}
	if agentCalls != 0 {
		t.Fatalf("second run called agent %d times", agentCalls)
	}
}

func TestValidationPostReportFailuresWriteRunRecord(t *testing.T) {
	var (
		f          = newLoopFixture(t)
		agentCalls = 0
		newCalls   = 0
		cmd        *PromptLoopCmd
		err        error
	)

	var cases = []struct {
		report  string
		queue   string
		payload string
		wantSub string
	}{
		{
			report:  "20261214-1100__bad-ver",
			queue:   "20261214-bad-ver.json",
			payload: `{"version":2,"report":"20261214-1100__bad-ver","feature":{"none":{}},"systemPrompt":"bug","type":"bug"}`,
			wantSub: "unsupported queue payload version",
		},
		{
			report:  "20261214-1101__bad-existing",
			queue:   "20261214-bad-existing.json",
			payload: `{"version":1,"report":"20261214-1101__bad-existing","feature":{"existing":"099-missing"},"systemPrompt":"bug","type":"bug"}`,
			wantSub: "does not exist",
		},
		{
			report:  "20261214-1102__bad-new-prefix",
			queue:   "20261214-bad-new-prefix.json",
			payload: `{"version":1,"report":"20261214-1102__bad-new-prefix","feature":{"new":"089-with-num"},"systemPrompt":"bug","type":"feature request"}`,
			wantSub: "invalid feature.new",
		},
		{
			report:  "20261214-1103__bad-new-upper",
			queue:   "20261214-bad-new-upper.json",
			payload: `{"version":1,"report":"20261214-1103__bad-new-upper","feature":{"new":"BadName"},"systemPrompt":"bug","type":"feature request"}`,
			wantSub: "invalid feature.new",
		},
		{
			report:  "20261214-1104__bad-sysprompt-missing",
			queue:   "20261214-bad-sysprompt-missing.json",
			payload: `{"version":1,"report":"20261214-1104__bad-sysprompt-missing","feature":{"new":"valid-name"},"systemPrompt":"does-not-exist","type":"feature request"}`,
			wantSub: "not found",
		},
		{
			report:  "20261214-1105__bad-sysprompt-readme",
			queue:   "20261214-bad-sysprompt-readme.json",
			payload: `{"version":1,"report":"20261214-1105__bad-sysprompt-readme","feature":{"none":{}},"systemPrompt":"README","type":"bug"}`,
			wantSub: "invalid systemPrompt",
		},
		{
			report:  "20261214-1106__bad-sysprompt-trav",
			queue:   "20261214-bad-sysprompt-trav.json",
			payload: `{"version":1,"report":"20261214-1106__bad-sysprompt-trav","feature":{"none":{}},"systemPrompt":"../secret","type":"bug"}`,
			wantSub: "invalid systemPrompt",
		},
	}

	for _, tc := range cases {
		f.addReport(t, tc.report)
		f.addQueue(t, tc.queue, tc.payload)
	}

	cmd = newTestCmd(f, func(_ context.Context, _ AgentRequest) AgentResult {
		agentCalls++
		return AgentResult{
			ExitCode: 0,
		}
	})
	cmd.runNewFeat = func(_ context.Context, _, _, _ string) (string, error) {
		newCalls++
		return "012-valid-name", nil
	}

	if err = cmd.RunContext(context.Background()); err != nil {
		t.Fatalf("RunContext: %v", err)
	}
	if agentCalls != 0 {
		t.Fatalf("expected 0 agent calls, got %d", agentCalls)
	}
	if newCalls != 0 {
		t.Fatalf("expected 0 features new calls when systemPrompt is invalid, got %d", newCalls)
	}
	for _, tc := range cases {
		var rec = readJSONT[runRecord](t, filepath.Join(f.bugsDir, tc.report, runRecordFile))
		if rec.State != "failed" {
			t.Errorf("%s state = %q, want failed", tc.report, rec.State)
		}
		if !strings.Contains(rec.Reason, tc.wantSub) {
			t.Errorf("%s reason = %q, want substring %q", tc.report, rec.Reason, tc.wantSub)
		}
		if rec.QueueFile == "" || rec.QueuedAt == "" || rec.EndedAt == "" {
			t.Errorf("%s missing fields: %+v", tc.report, rec)
		}
	}
}

func TestEnvPairMismatchRefusesRun(t *testing.T) {
	var (
		f          = newLoopFixture(t)
		agentCalls = 0
		cmd        *PromptLoopCmd
		rec        runRecord
		err        error
	)
	// Corrupt .envrc.local in the implementation worktree.
	writeT(t, f.implTree, ".envrc.local", "export FEATURE_NO=999\nexport FEATURE_NAME=wrong-feature\n")
	f.addReport(t, "20261214-1200__env-mismatch")
	f.addQueue(t, "20261214-env-mismatch.json", `{
  "version": 1,
  "report": "20261214-1200__env-mismatch",
  "feature": {"existing": "010-existing-attached"},
  "systemPrompt": "bug",
  "type": "bug",
  "kind": "prompt"
}`)

	cmd = newTestCmd(f, func(_ context.Context, _ AgentRequest) AgentResult {
		agentCalls++
		return AgentResult{
			ExitCode: 0,
		}
	})
	if err = cmd.RunContext(context.Background()); err != nil {
		t.Fatalf("RunContext: %v", err)
	}
	if agentCalls != 0 {
		t.Fatalf("expected 0 agent calls on env mismatch, got %d", agentCalls)
	}
	rec = readJSONT[runRecord](t, filepath.Join(f.bugsDir, "20261214-1200__env-mismatch", runRecordFile))
	if rec.State != "failed" || !strings.Contains(rec.Reason, "disagrees with branch") {
		t.Fatalf("unexpected run record: %+v", rec)
	}
}

func TestTreeResolutionAndLifecycle(t *testing.T) {
	var (
		f           = newLoopFixture(t)
		seenReqs    = map[string]AgentRequest{}
		runningSeen = map[string]runRecord{}
		cmd         *PromptLoopCmd
		err         error
	)

	// 1. Attached existing feature -> runs in implTree
	f.addReport(t, "20261214-1300__attached")
	f.addQueue(t, "20261214-attached.json", `{
  "version": 1,
  "report": "20261214-1300__attached",
  "feature": {"existing": "010-existing-attached"},
  "systemPrompt": "bug",
  "type": "bug",
  "kind": "prompt",
  "queuedAt": "2026-12-14T13:00:00Z"
}`)

	// 2. Unattached existing feature -> falls back to planTree
	f.addReport(t, "20261214-1301__unattached")
	f.addQueue(t, "20261214-unattached.json", `{
  "version": 1,
  "report": "20261214-1301__unattached",
  "feature": {"existing": "011-existing-unattached"},
  "systemPrompt": "feature-request",
  "type": "feature request",
  "kind": "prompt",
  "queuedAt": "2026-12-14T13:01:00Z"
}`)

	// 3. feature.none -> planTree
	f.addReport(t, "20261214-1302__none")
	f.addQueue(t, "20261214-none.json", `{
  "version": 1,
  "report": "20261214-1302__none",
  "feature": {"none": {}},
  "systemPrompt": "general",
  "type": "question",
  "kind": "prompt",
  "queuedAt": "2026-12-14T13:02:00Z"
}`)

	// 4. feature.new -> invokes features new & runs in planTree
	f.addReport(t, "20261214-1303__brand-new")
	f.addQueue(t, "20261214-brand-new.json", `{
  "version": 1,
  "report": "20261214-1303__brand-new",
  "feature": {"new": "shiny-widget"},
  "systemPrompt": "feature-request",
  "type": "feature request",
  "kind": "prompt",
  "queuedAt": "2026-12-14T13:03:00Z"
}`)

	cmd = newTestCmd(f, func(_ context.Context, req AgentRequest) AgentResult {
		if req.OnStart != nil {
			req.OnStart(4242)
		}
		for _, rep := range []string{
			"20261214-1300__attached",
			"20261214-1301__unattached",
			"20261214-1302__none",
			"20261214-1303__brand-new",
		} {
			if strings.Contains(req.PromptLine, rep) {
				seenReqs[rep] = req
				runningSeen[rep] = readJSONT[runRecord](t, filepath.Join(f.bugsDir, rep, runRecordFile))
			}
		}
		return AgentResult{
			Output:   "Agent completed work.\n",
			ExitCode: 0,
		}
	})
	cmd.runNewFeat = func(_ context.Context, planTree, featuresDir, name string) (string, error) {
		var reserved = "012-" + name
		writeT(t, planTree, filepath.Join(featuresDir, reserved, "frd.md"), "# "+name+"\n")
		return reserved, nil
	}

	if err = cmd.RunContext(context.Background()); err != nil {
		t.Fatalf("RunContext: %v", err)
	}

	// Verify attached feature
	var reqAttached = seenReqs["20261214-1300__attached"]
	if reqAttached.Worktree != f.implTree {
		t.Errorf("attached worktree = %q, want %q", reqAttached.Worktree, f.implTree)
	}
	if !strings.Contains(reqAttached.SystemPrompt, "fix the bug") {
		t.Errorf("attached systemPrompt = %q", reqAttached.SystemPrompt)
	}
	if !strings.HasPrefix(reqAttached.PromptLine, "Fix the bug in ") {
		t.Errorf("attached promptLine = %q", reqAttached.PromptLine)
	}
	if runningSeen["20261214-1300__attached"].State != "running" || runningSeen["20261214-1300__attached"].PID != 4242 {
		t.Errorf("running record for attached: %+v", runningSeen["20261214-1300__attached"])
	}
	var doneAttached = readJSONT[runRecord](t, filepath.Join(f.bugsDir, "20261214-1300__attached", runRecordFile))
	if doneAttached.State != "done" || doneAttached.ExitCode == nil || *doneAttached.ExitCode != 0 || doneAttached.Branch != "010-existing-attached" {
		t.Errorf("done record for attached: %+v", doneAttached)
	}
	// Queue file must stay intact.
	if _, err = os.Stat(filepath.Join(f.bugsDir, "prompts", "20261214-attached.json")); err != nil {
		t.Errorf("queue file removed: %v", err)
	}
	// prompt-output.md must hold agent output.
	var outBytes, readErr = os.ReadFile(filepath.Join(f.bugsDir, "20261214-1300__attached", runOutputFile))
	if readErr != nil || string(outBytes) != "Agent completed work.\n" {
		t.Errorf("prompt-output.md = %q, err=%v", string(outBytes), readErr)
	}

	// Verify unattached fallback
	var doneUnattached = readJSONT[runRecord](t, filepath.Join(f.bugsDir, "20261214-1301__unattached", runRecordFile))
	if doneUnattached.Worktree != f.planTree || doneUnattached.Branch != "plan" || doneUnattached.Fallback == "" {
		t.Errorf("unattached record = %+v", doneUnattached)
	}

	// Verify feature.none
	var reqNone = seenReqs["20261214-1302__none"]
	if reqNone.Worktree != f.planTree || !strings.HasPrefix(reqNone.PromptLine, "Answer the question in .bugreports/20261214-1302__none/report.md.") {
		t.Errorf("none req = %+v", reqNone)
	}

	// Verify feature.new
	var reqNew = seenReqs["20261214-1303__brand-new"]
	if reqNew.Worktree != f.planTree || !strings.Contains(reqNew.PromptLine, "docs/features/012-shiny-widget") {
		t.Errorf("new req = %+v", reqNew)
	}
	var doneNew = readJSONT[runRecord](t, filepath.Join(f.bugsDir, "20261214-1303__brand-new", runRecordFile))
	if doneNew.State != "done" || doneNew.Feature != "012-shiny-widget" || doneNew.Branch != "plan" {
		t.Errorf("done new record = %+v", doneNew)
	}

	// Verify idempotence: running again invokes agent 0 times.
	var secondCalls = 0
	cmd.runAgent = func(_ context.Context, _ AgentRequest) AgentResult {
		secondCalls++
		return AgentResult{
			ExitCode: 0,
		}
	}
	if err = cmd.RunContext(context.Background()); err != nil {
		t.Fatalf("second RunContext: %v", err)
	}
	if secondCalls != 0 {
		t.Fatalf("idempotence broken: second run invoked agent %d times", secondCalls)
	}
}

func TestNewFeatureFailureEndsRunFailed(t *testing.T) {
	var (
		f          = newLoopFixture(t)
		agentCalls = 0
		cmd        *PromptLoopCmd
		rec        runRecord
		err        error
	)
	f.addReport(t, "20261214-1400__new-fail")
	f.addQueue(t, "20261214-new-fail.json", `{
  "version": 1,
  "report": "20261214-1400__new-fail",
  "feature": {"new": "offline-widget"},
  "systemPrompt": "feature-request",
  "type": "feature request",
  "kind": "prompt"
}`)
	cmd = newTestCmd(f, func(_ context.Context, _ AgentRequest) AgentResult {
		agentCalls++
		return AgentResult{
			ExitCode: 0,
		}
	})
	cmd.runNewFeat = func(_ context.Context, _, _, _ string) (string, error) {
		return "", errors.New("features new: the pull of plan from origin failed")
	}
	if err = cmd.RunContext(context.Background()); err != nil {
		t.Fatalf("RunContext: %v", err)
	}
	if agentCalls != 0 {
		t.Fatalf("expected 0 agent calls when features new fails, got %d", agentCalls)
	}
	rec = readJSONT[runRecord](t, filepath.Join(f.bugsDir, "20261214-1400__new-fail", runRecordFile))
	if rec.State != "failed" || !strings.Contains(rec.Reason, "pull of plan from origin failed") {
		t.Fatalf("unexpected run record: %+v", rec)
	}
}

func TestAgentFailureRecordsExitCodeAndOutput(t *testing.T) {
	var (
		f   = newLoopFixture(t)
		cmd *PromptLoopCmd
		rec runRecord
		out []byte
		err error
	)
	f.addReport(t, "20261214-1410__agent-err")
	f.addQueue(t, "20261214-agent-err.json", `{
  "version": 1,
  "report": "20261214-1410__agent-err",
  "feature": {"none": {}},
  "systemPrompt": "bug",
  "type": "bug",
  "kind": "prompt"
}`)
	cmd = newTestCmd(f, func(_ context.Context, _ AgentRequest) AgentResult {
		return AgentResult{
			Output:   "partial reply\n",
			Stderr:   "quota exceeded\nmore details\n",
			ExitCode: 3,
			Err:      errors.New("exit status 3"),
		}
	})
	if err = cmd.RunContext(context.Background()); err != nil {
		t.Fatalf("RunContext: %v", err)
	}
	rec = readJSONT[runRecord](t, filepath.Join(f.bugsDir, "20261214-1410__agent-err", runRecordFile))
	if rec.State != "failed" || rec.ExitCode == nil || *rec.ExitCode != 3 {
		t.Fatalf("unexpected failed record: %+v", rec)
	}
	if !strings.Contains(rec.Reason, "quota exceeded") {
		t.Errorf("reason = %q, want quota exceeded", rec.Reason)
	}
	if out, err = os.ReadFile(filepath.Join(f.bugsDir, "20261214-1410__agent-err", runOutputFile)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "partial reply") || !strings.Contains(string(out), "quota exceeded") {
		t.Errorf("prompt-output.md = %q", string(out))
	}
}

func TestHeartbeatWrittenAtomically(t *testing.T) {
	var (
		f   = newLoopFixture(t)
		cmd = newTestCmd(f, func(_ context.Context, _ AgentRequest) AgentResult {
			return AgentResult{
				ExitCode: 0,
			}
		})
		hb  heartbeatRecord
		err error
	)
	if err = cmd.RunContext(context.Background()); err != nil {
		t.Fatalf("RunContext: %v", err)
	}
	hb = readJSONT[heartbeatRecord](t, filepath.Join(f.bugsDir, heartbeatFile))
	if hb.PID != os.Getpid() {
		t.Errorf("heartbeat pid = %d, want %d", hb.PID, os.Getpid())
	}
	if hb.Workspace != f.planTree {
		t.Errorf("heartbeat workspace = %q, want %q", hb.Workspace, f.planTree)
	}
	if _, err = time.Parse(time.RFC3339, hb.StartedAt); err != nil {
		t.Errorf("invalid startedAt %q: %v", hb.StartedAt, err)
	}
	if _, err = time.Parse(time.RFC3339, hb.LastScan); err != nil {
		t.Errorf("invalid lastScan %q: %v", hb.LastScan, err)
	}
}

func TestWatchDetectsNewFileBeforePoll(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("inotify fast-wakeup test is Linux-only")
	}
	var (
		f      = newLoopFixture(t)
		doneCh = make(chan string, 1)
		ctx    context.Context
		cancel context.CancelFunc
		errCh  = make(chan error, 1)
		cmd    *PromptLoopCmd
	)
	f.addReport(t, "20261214-1500__watch-test")
	cmd = newTestCmd(f, func(_ context.Context, req AgentRequest) AgentResult {
		doneCh <- req.PromptLine
		return AgentResult{
			Output:   "watched ok\n",
			ExitCode: 0,
		}
	})
	cmd.Once = false
	cmd.Poll = 30 * time.Second
	cmd.Heartbeat = 30 * time.Second

	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	go func() {
		errCh <- cmd.RunContext(ctx)
	}()

	// Wait briefly for watcher startup (heartbeat written).
	var deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(f.bugsDir, heartbeatFile)); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond)

	// Drop a queue file; inotify should wake the loop long before the 30s poll.
	f.addQueue(t, "20261214-watch-test.json", `{
  "version": 1,
  "report": "20261214-1500__watch-test",
  "feature": {"none": {}},
  "systemPrompt": "bug",
  "type": "bug",
  "kind": "prompt"
}`)

	select {
	case got := <-doneCh:
		if !strings.Contains(got, "20261214-1500__watch-test") {
			t.Errorf("unexpected prompt line: %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("watcher did not wake up before timeout")
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("RunContext returned error on cancel: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunContext did not exit promptly on cancel")
	}
}

func TestRealExecAgentWithFakeBinary(t *testing.T) {
	var (
		f          = newLoopFixture(t)
		scriptPath = filepath.Join(f.tmp, "fake-claude")
		argsFile   = filepath.Join(f.tmp, "captured-args.txt")
		script     = fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$@\" > %q\npwd >> %q\necho \"hello from fake agent\"\n", argsFile, argsFile)
		cmd        *PromptLoopCmd
		captured   []byte
		rec        runRecord
		err        error
	)
	if err = os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	f.addReport(t, "20261214-1600__exec-test")
	f.addQueue(t, "20261214-exec-test.json", `{
  "version": 1,
  "report": "20261214-1600__exec-test",
  "feature": {"existing": "010-existing-attached"},
  "systemPrompt": "bug",
  "type": "bug",
  "kind": "prompt"
}`)
	cmd = NewPromptLoopCmd()
	cmd.Bugs = f.bugsDir
	cmd.Workspace = f.planTree
	cmd.Agent = scriptPath
	cmd.Once = true
	cmd.out = &bytes.Buffer{}
	cmd.errOut = &bytes.Buffer{}

	if err = cmd.RunContext(context.Background()); err != nil {
		t.Fatalf("RunContext: %v", err)
	}
	rec = readJSONT[runRecord](t, filepath.Join(f.bugsDir, "20261214-1600__exec-test", runRecordFile))
	if rec.State != "done" || rec.PID == 0 || rec.ExitCode == nil || *rec.ExitCode != 0 {
		t.Fatalf("unexpected run record: %+v", rec)
	}
	if captured, err = os.ReadFile(argsFile); err != nil {
		t.Fatal(err)
	}
	var text = string(captured)
	if !strings.Contains(text, "-p\n--append-system-prompt\nSYSTEM PROMPT: fix the bug, commit nothing.\n") {
		t.Errorf("captured argv missing expected flags/system prompt:\n%s", text)
	}
	if !strings.Contains(text, f.implTree) {
		t.Errorf("captured cwd does not match implTree %s:\n%s", f.implTree, text)
	}
	var outBytes, readErr = os.ReadFile(filepath.Join(f.bugsDir, "20261214-1600__exec-test", runOutputFile))
	if readErr != nil || string(outBytes) != "hello from fake agent\n" {
		t.Errorf("prompt-output.md = %q, err=%v", string(outBytes), readErr)
	}
}
