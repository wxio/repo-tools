package promptloop

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/wxio/repo-tools/features"
)

const (
	defaultSpecBranch  = "plan"
	defaultFeaturesDir = "docs/features"
	defaultEnvFile     = ".envrc.local"
	defaultEnvNumber   = "FEATURE_NO"
	defaultEnvName     = "FEATURE_NAME"
)

// repoSettings holds the workspace conventions read from
// .repo-tools-features.json, falling back to standard defaults when absent.
type repoSettings struct {
	specBranch  string
	featuresDir string
	envFile     string
	envNumber   string
	envName     string
}

// worktreeInfo is one entry from `git worktree list --porcelain`.
type worktreeInfo struct {
	path   string
	branch string
}

// resolvedTarget is the worktree, branch, and feature chosen for a run.
type resolvedTarget struct {
	worktree    string
	branch      string
	feature     string
	featuresDir string
	fallback    string
	isNew       bool
}

// NewFeatureRunner reserves a new feature number on the spec branch and
// returns the reserved feature directory name (e.g. "090-widget").
type NewFeatureRunner func(ctx context.Context, planTree, featuresDir, name string) (string, error)

func loadRepoSettings(workspaceAbs string) repoSettings {
	var (
		cfg *features.Config
		err error
	)
	if cfg, err = features.Load(workspaceAbs); err == nil && cfg != nil {
		return repoSettings{
			specBranch:  cfg.Spec,
			featuresDir: cfg.FeaturesDir,
			envFile:     cfg.EnvFile,
			envNumber:   cfg.EnvNumber,
			envName:     cfg.EnvName,
		}
	}
	return repoSettings{
		specBranch:  defaultSpecBranch,
		featuresDir: defaultFeaturesDir,
		envFile:     defaultEnvFile,
		envNumber:   defaultEnvNumber,
		envName:     defaultEnvName,
	}
}

// resolveTargetAndPrompt chooses the worktree for a validated feature
// selection and loads system-prompts/<systemPrompt>.md from that checkout.
// For feature.new, systemPrompt is verified in the spec tree before invoking
// features new so an invalid system prompt never reserves a number.
func (c *PromptLoopCmd) resolveTargetAndPrompt(ctx context.Context, workspaceAbs string, feat featureSelection, systemPrompt string) (resolvedTarget, string, error) {
	var (
		settings  = loadRepoSettings(workspaceAbs)
		trees     []worktreeInfo
		planTree  string
		promptTxt string
		err       error
	)
	if trees, err = listWorktrees(workspaceAbs); err != nil {
		return resolvedTarget{}, "", fmt.Errorf("listing git worktrees: %w", err)
	}
	for _, t := range trees {
		if t.branch == settings.specBranch {
			planTree = t.path
			break
		}
	}

	switch feat.kind {
	case "none":
		if planTree == "" {
			return resolvedTarget{}, "", fmt.Errorf("no worktree has branch %q checked out", settings.specBranch)
		}
		if promptTxt, err = loadSystemPrompt(planTree, systemPrompt); err != nil {
			return resolvedTarget{}, "", err
		}
		return resolvedTarget{
			worktree:    planTree,
			branch:      settings.specBranch,
			featuresDir: settings.featuresDir,
		}, promptTxt, nil

	case "existing":
		var implTree string
		for _, t := range trees {
			if t.branch == feat.name {
				implTree = t.path
				break
			}
		}
		if implTree != "" {
			if err = verifyFeatureDirExists(implTree, planTree, settings.featuresDir, feat.name); err != nil {
				return resolvedTarget{}, "", err
			}
			if err = verifyEnvPair(implTree, settings, feat.name); err != nil {
				return resolvedTarget{}, "", err
			}
			if promptTxt, err = loadSystemPrompt(implTree, systemPrompt); err != nil {
				return resolvedTarget{}, "", err
			}
			return resolvedTarget{
				worktree:    implTree,
				branch:      feat.name,
				feature:     feat.name,
				featuresDir: settings.featuresDir,
			}, promptTxt, nil
		}
		if planTree == "" {
			return resolvedTarget{}, "", fmt.Errorf("no worktree holds branch %q and no worktree has %q checked out", feat.name, settings.specBranch)
		}
		if err = verifyFeatureDirExists(planTree, "", settings.featuresDir, feat.name); err != nil {
			return resolvedTarget{}, "", err
		}
		if promptTxt, err = loadSystemPrompt(planTree, systemPrompt); err != nil {
			return resolvedTarget{}, "", err
		}
		return resolvedTarget{
			worktree:    planTree,
			branch:      settings.specBranch,
			feature:     feat.name,
			featuresDir: settings.featuresDir,
			fallback:    fmt.Sprintf("no worktree holds branch %s; running in %s tree", feat.name, settings.specBranch),
		}, promptTxt, nil

	case "new":
		var reserved string
		if planTree == "" {
			return resolvedTarget{}, "", fmt.Errorf("no worktree has branch %q checked out", settings.specBranch)
		}
		if promptTxt, err = loadSystemPrompt(planTree, systemPrompt); err != nil {
			return resolvedTarget{}, "", err
		}
		if reserved, err = c.newFeatureRunner()(ctx, planTree, settings.featuresDir, feat.name); err != nil {
			return resolvedTarget{}, "", fmt.Errorf("reserving feature %q: %w", feat.name, err)
		}
		if !existingFeatureRe.MatchString(reserved) {
			return resolvedTarget{}, "", fmt.Errorf("invalid reserved feature directory %q", reserved)
		}
		return resolvedTarget{
			worktree:    planTree,
			branch:      settings.specBranch,
			feature:     reserved,
			featuresDir: settings.featuresDir,
			isNew:       true,
		}, promptTxt, nil

	default:
		return resolvedTarget{}, "", fmt.Errorf("unsupported feature kind %q", feat.kind)
	}
}

func listWorktrees(dir string) ([]worktreeInfo, error) {
	var (
		cmd   = exec.Command("git", "-C", dir, "worktree", "list", "--porcelain")
		errb  bytes.Buffer
		out   []byte
		trees []worktreeInfo
		err   error
	)
	cmd.Stderr = &errb
	if out, err = cmd.Output(); err != nil {
		return nil, fmt.Errorf("git worktree list: %v: %s", err, strings.TrimSpace(errb.String()))
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			trees = append(trees, worktreeInfo{
				path: p,
			})
		}
		if b, ok := strings.CutPrefix(line, "branch refs/heads/"); ok && len(trees) > 0 {
			trees[len(trees)-1].branch = b
		}
	}
	return trees, nil
}

// verifyFeatureDirExists confirms that <featuresDir>/<feature> exists as a real
// directory in primaryTree (or fallbackTree when provided).
func verifyFeatureDirExists(primaryTree, fallbackTree, featuresDir, feature string) error {
	var (
		checkDir = func(tree string) bool {
			var (
				base = filepath.Join(tree, featuresDir)
				p    = filepath.Join(base, feature)
				info os.FileInfo
				err  error
			)
			if info, err = os.Lstat(p); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return false
			}
			return verifyContained(base, p) == nil
		}
	)
	if checkDir(primaryTree) {
		return nil
	}
	if fallbackTree != "" && checkDir(fallbackTree) {
		return nil
	}
	return fmt.Errorf("feature directory %s/%s does not exist", featuresDir, feature)
}

// verifyEnvPair checks the tree's env file (e.g. .envrc.local). When the file
// exists and sets either envNumber or envName, both must agree with the branch
// "<nnn>-<name>".
func verifyEnvPair(tree string, settings repoSettings, branch string) error {
	var (
		envPath = filepath.Join(tree, settings.envFile)
		src     []byte
		gotNo   string
		gotName string
		wantNo  = branch[:3]
		wantNm  = branch[4:]
		err     error
	)
	if src, err = os.ReadFile(envPath); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("reading %s: %w", settings.envFile, err)
	}
	gotNo = parseEnvExport(string(src), settings.envNumber)
	gotName = parseEnvExport(string(src), settings.envName)
	if gotNo == "" && gotName == "" {
		return nil
	}
	if gotNo != wantNo || gotName != wantNm {
		return fmt.Errorf("%s disagrees with branch %s (%s=%q %s=%q)",
			settings.envFile, branch, settings.envNumber, gotNo, settings.envName, gotName)
	}
	return nil
}

func parseEnvExport(content, key string) string {
	var prefix = key + "="
	for _, raw := range strings.Split(content, "\n") {
		var line = strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, prefix); ok {
			v = strings.TrimSpace(v)
			if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
				v = v[1 : len(v)-1]
			}
			return v
		}
	}
	return ""
}

// execNewFeature runs `<self> features new <name>` in planTree and extracts the
// reserved `<nnn>-<name>` directory.
func execNewFeature(ctx context.Context, planTree, featuresDir, name string) (string, error) {
	var (
		exe      string
		cmd      *exec.Cmd
		out      []byte
		reserved string
		err      error
	)
	if exe, err = os.Executable(); err != nil {
		return "", fmt.Errorf("locating current binary: %w", err)
	}
	cmd = exec.CommandContext(ctx, exe, "features", "new", name)
	cmd.Dir = planTree
	if out, err = cmd.CombinedOutput(); err != nil {
		var msg = strings.TrimSpace(string(out))
		if msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return "", err
	}
	if reserved = extractReservedFeature(string(out), planTree, featuresDir, name); reserved == "" {
		return "", fmt.Errorf("features new succeeded but reserved directory for %q was not found", name)
	}
	return reserved, nil
}

func extractReservedFeature(stdout, planTree, featuresDir, name string) string {
	var (
		re      = regexp.MustCompile(`\b([0-9]{3}-` + regexp.QuoteMeta(name) + `)\b`)
		matches = re.FindStringSubmatch(stdout)
		entries []os.DirEntry
		suffix  = "-" + name
		err     error
	)
	if len(matches) == 2 {
		return matches[1]
	}
	if entries, err = os.ReadDir(filepath.Join(planTree, featuresDir)); err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() && existingFeatureRe.MatchString(e.Name()) && strings.HasSuffix(e.Name(), suffix) {
			return e.Name()
		}
	}
	return ""
}
