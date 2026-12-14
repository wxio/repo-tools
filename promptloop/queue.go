package promptloop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	// queueFileRe validates a queue filename: <yyyymmdd>-<slug>.json.
	queueFileRe = regexp.MustCompile(`^[0-9]{8}-[a-z0-9-]+\.json$`)

	// reportNameRe validates a report folder name: <YYYYMMDD-HHMM>__<slug>.
	reportNameRe = regexp.MustCompile(`^[0-9]{8}-[0-9]{4}__[A-Za-z0-9_-]+$`)

	// existingFeatureRe validates an existing feature directory name: <nnn>-<name>.
	existingFeatureRe = regexp.MustCompile(`^[0-9]{3}-[a-z0-9-]+$`)

	// newFeatureRe validates a new feature kebab-case name.
	newFeatureRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

	// numberedPrefixRe rejects a new feature name that already carries a number prefix.
	numberedPrefixRe = regexp.MustCompile(`^[0-9]{3}-`)

	// digitsOnlyRe rejects a new feature name that is digits alone.
	digitsOnlyRe = regexp.MustCompile(`^[0-9]+$`)
)

// queueItem is one candidate *.json file discovered in <bugs>/prompts/.
type queueItem struct {
	name      string
	path      string
	sortTime  time.Time
	hasTime   bool
}

// queuePayload is the JSON object written into <bugs>/prompts/<yyyymmdd>-<desc>.json.
type queuePayload struct {
	Version      int              `json:"version"`
	Report       string           `json:"report"`
	FeatureRaw   json.RawMessage  `json:"feature"`
	Feature      featureSelection `json:"-"`
	SystemPrompt string           `json:"systemPrompt"`
	Type         string           `json:"type"`
	Kind         string           `json:"kind"`
	QueuedAt     string           `json:"queuedAt"`
}

// featureSelection is the validated union from payload.feature.
type featureSelection struct {
	kind string // "existing", "new", or "none"
	name string // "<nnn>-<name>" for existing, "<name>" for new, "" for none
}

// failedSidecar is written beside a queue file when validation fails before a
// valid report folder with report.md is confirmed.
type failedSidecar struct {
	State     string `json:"state"`
	Reason    string `json:"reason"`
	QueueFile string `json:"queueFile"`
	FailedAt  string `json:"failedAt"`
}

// runRecord is the JSON written to <bugs>/<report>/prompt-run.json.
type runRecord struct {
	State        string `json:"state"`
	QueueFile    string `json:"queueFile"`
	Report       string `json:"report"`
	Feature      string `json:"feature,omitempty"`
	SystemPrompt string `json:"systemPrompt,omitempty"`
	Worktree     string `json:"worktree,omitempty"`
	Branch       string `json:"branch,omitempty"`
	Fallback     string `json:"fallback,omitempty"`
	PID          int    `json:"pid,omitempty"`
	ExitCode     *int   `json:"exitCode,omitempty"`
	Reason       string `json:"reason,omitempty"`
	QueuedAt     string `json:"queuedAt"`
	StartedAt    string `json:"startedAt,omitempty"`
	EndedAt      string `json:"endedAt,omitempty"`
}

// scanQueue reads promptsDir and returns all pending *.json queue files,
// ignoring dotfiles, directories, *.failed.json sidecars, and queue files that
// already have a sibling .failed.json sidecar. Items are ordered oldest first
// by payload queuedAt (when parseable), falling back to file mtime, then
// filename.
func scanQueue(promptsDir string) ([]queueItem, error) {
	var (
		entries []os.DirEntry
		items   []queueItem
		err     error
	)
	if entries, err = os.ReadDir(promptsDir); err != nil {
		return nil, err
	}
	for _, e := range entries {
		var (
			name        = e.Name()
			fullPath    string
			sidecarPath string
			info        os.FileInfo
			sortTime    time.Time
			hasTime     bool
		)
		if strings.HasPrefix(name, ".") {
			continue
		}
		if strings.HasSuffix(name, ".failed.json") || !strings.HasSuffix(name, ".json") {
			continue
		}
		fullPath = filepath.Join(promptsDir, name)
		if info, err = os.Lstat(fullPath); err != nil {
			continue
		}
		if info.IsDir() {
			continue
		}
		sidecarPath = sidecarPathFor(promptsDir, name)
		if _, err = os.Stat(sidecarPath); err == nil {
			continue
		}
		sortTime = info.ModTime()
		hasTime = true
		if info.Mode().IsRegular() {
			if qt, ok := peekQueuedAt(fullPath); ok {
				sortTime = qt
			}
		}
		items = append(items, queueItem{
			name:     name,
			path:     fullPath,
			sortTime: sortTime,
			hasTime:  hasTime,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].sortTime.Equal(items[j].sortTime) {
			return items[i].sortTime.Before(items[j].sortTime)
		}
		return items[i].name < items[j].name
	})
	return items, nil
}

func peekQueuedAt(path string) (time.Time, bool) {
	var (
		data []byte
		meta struct {
			QueuedAt string `json:"queuedAt"`
		}
		parsed time.Time
		err    error
	)
	if data, err = os.ReadFile(path); err != nil {
		return time.Time{}, false
	}
	if err = json.Unmarshal(data, &meta); err != nil || meta.QueuedAt == "" {
		return time.Time{}, false
	}
	if parsed, err = time.Parse(time.RFC3339Nano, meta.QueuedAt); err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

func sidecarPathFor(promptsDir, queueName string) string {
	var base = strings.TrimSuffix(queueName, ".json")
	return filepath.Join(promptsDir, base+".failed.json")
}

func writeFailedSidecar(promptsDir, queueName, queueRel, reason string, now time.Time) error {
	var rec = failedSidecar{
		State:     "failed",
		Reason:    reason,
		QueueFile: queueRel,
		FailedAt:  formatTime(now),
	}
	return writeJSONAtomic(sidecarPathFor(promptsDir, queueName), rec)
}

// validateQueueHead checks everything required before a report folder is
// trusted: queue filename shape, regular file inside promptsDir (no symlink
// escape), valid JSON object, valid report name, and an existing report.md
// inside <bugs>/<report>/ with no symlink escape.
func validateQueueHead(bugsAbs, promptsDir string, item queueItem) (queuePayload, string, error) {
	var (
		info       os.FileInfo
		data       []byte
		payload    queuePayload
		reportDir  string
		reportPath string
		err        error
	)
	if !queueFileRe.MatchString(item.name) {
		return queuePayload{}, "", fmt.Errorf("queue filename %q does not match ^[0-9]{8}-[a-z0-9-]+\\.json$", item.name)
	}
	if info, err = os.Lstat(item.path); err != nil {
		return queuePayload{}, "", fmt.Errorf("stat queue file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return queuePayload{}, "", fmt.Errorf("queue file %q is not a regular file", item.name)
	}
	if err = verifyContained(promptsDir, item.path); err != nil {
		return queuePayload{}, "", fmt.Errorf("queue file path escapes prompts directory: %w", err)
	}
	if data, err = os.ReadFile(item.path); err != nil {
		return queuePayload{}, "", fmt.Errorf("reading queue file: %w", err)
	}
	if err = json.Unmarshal(data, &payload); err != nil {
		return queuePayload{}, "", fmt.Errorf("malformed queue JSON: %w", err)
	}
	if !reportNameRe.MatchString(payload.Report) {
		return queuePayload{}, "", fmt.Errorf("invalid report name %q", payload.Report)
	}
	reportDir = filepath.Join(bugsAbs, payload.Report)
	if info, err = os.Lstat(reportDir); err != nil {
		return queuePayload{}, "", fmt.Errorf("report directory %q not found: %w", payload.Report, err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return queuePayload{}, "", fmt.Errorf("report path %q is not a directory", payload.Report)
	}
	if err = verifyContained(bugsAbs, reportDir); err != nil {
		return queuePayload{}, "", fmt.Errorf("report directory escapes reports root: %w", err)
	}
	reportPath = filepath.Join(reportDir, reportFile)
	if info, err = os.Lstat(reportPath); err != nil {
		return queuePayload{}, "", fmt.Errorf("report %q is missing %s", payload.Report, reportFile)
	}
	if !info.Mode().IsRegular() {
		return queuePayload{}, "", fmt.Errorf("%s in %q is not a regular file", reportFile, payload.Report)
	}
	if err = verifyContained(reportDir, reportPath); err != nil {
		return queuePayload{}, "", fmt.Errorf("%s escapes report directory: %w", reportFile, err)
	}
	return payload, reportDir, nil
}

// validatePayloadBody checks the remaining payload fields once a report folder
// has been confirmed.
func validatePayloadBody(payload *queuePayload) error {
	var (
		feat featureSelection
		err  error
	)
	if payload.Version != 1 {
		return fmt.Errorf("unsupported queue payload version %d (want 1)", payload.Version)
	}
	if feat, err = parseFeatureUnion(payload.FeatureRaw); err != nil {
		return err
	}
	payload.Feature = feat
	if strings.TrimSpace(payload.SystemPrompt) == "" {
		return fmt.Errorf("missing systemPrompt")
	}
	if strings.ContainsAny(payload.SystemPrompt, `/\`) ||
		strings.Contains(payload.SystemPrompt, "..") ||
		strings.HasPrefix(payload.SystemPrompt, ".") ||
		strings.EqualFold(payload.SystemPrompt, "README") {
		return fmt.Errorf("invalid systemPrompt name %q", payload.SystemPrompt)
	}
	return nil
}

func parseFeatureUnion(raw json.RawMessage) (featureSelection, error) {
	var (
		obj map[string]json.RawMessage
		err error
	)
	if len(raw) == 0 {
		return featureSelection{}, fmt.Errorf("missing feature")
	}
	if err = json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return featureSelection{}, fmt.Errorf("feature must be a JSON object")
	}
	if len(obj) != 1 {
		return featureSelection{}, fmt.Errorf("feature must contain exactly one key (existing, new, or none)")
	}
	if v, ok := obj["existing"]; ok {
		var s string
		if err = json.Unmarshal(v, &s); err != nil {
			return featureSelection{}, fmt.Errorf("feature.existing must be a string")
		}
		if !existingFeatureRe.MatchString(s) {
			return featureSelection{}, fmt.Errorf("invalid feature.existing %q: expected ^[0-9]{3}-[a-z0-9-]+$", s)
		}
		return featureSelection{
			kind: "existing",
			name: s,
		}, nil
	}
	if v, ok := obj["new"]; ok {
		var s string
		if err = json.Unmarshal(v, &s); err != nil {
			return featureSelection{}, fmt.Errorf("feature.new must be a string")
		}
		if !isValidNewFeature(s) {
			return featureSelection{}, fmt.Errorf("invalid feature.new %q: expected kebab-case without a number prefix", s)
		}
		return featureSelection{
			kind: "new",
			name: s,
		}, nil
	}
	if v, ok := obj["none"]; ok {
		var m map[string]any
		if err = json.Unmarshal(v, &m); err != nil || m == nil || len(m) != 0 {
			return featureSelection{}, fmt.Errorf("feature.none must be an empty object {}")
		}
		return featureSelection{
			kind: "none",
		}, nil
	}
	return featureSelection{}, fmt.Errorf("feature key must be existing, new, or none")
}

func isValidNewFeature(name string) bool {
	if !newFeatureRe.MatchString(name) {
		return false
	}
	if numberedPrefixRe.MatchString(name) || digitsOnlyRe.MatchString(name) {
		return false
	}
	return true
}

// verifyContained resolves symlinks on both baseDir and targetPath and ensures
// targetPath sits strictly inside baseDir.
func verifyContained(baseDir, targetPath string) error {
	var (
		realBase   string
		realTarget string
		rel        string
		err        error
	)
	if realBase, err = filepath.EvalSymlinks(baseDir); err != nil {
		return err
	}
	if realTarget, err = filepath.EvalSymlinks(targetPath); err != nil {
		return err
	}
	if rel, err = filepath.Rel(realBase, realTarget); err != nil {
		return err
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s is outside %s", targetPath, baseDir)
	}
	return nil
}

// shownQueuePath returns a human-readable relative path for a queue file,
// preferring relative to workspaceAbs and falling back to <bugsBase>/prompts/<name>.
func shownQueuePath(workspaceAbs, bugsAbs, fileName string) string {
	var (
		full = filepath.Join(bugsAbs, promptsSubdir, fileName)
		rel  string
		err  error
	)
	if rel, err = filepath.Rel(workspaceAbs, full); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(filepath.Join(filepath.Base(bugsAbs), promptsSubdir, fileName))
}
