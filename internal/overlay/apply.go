package overlay

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
)

// ApplyOptions configures an on-disk overlay application.
type ApplyOptions struct {
	DryRun          bool
	Reload          bool
	SkipIfUnchanged bool
}

// Applier performs native AST config overlay, kernel validation, atomic writeback,
// hot reload, and stale connection closing.
type Applier struct {
	cfg    *config.Config
	client *mihomo.Client
}

// NewApplier constructs a native Phase 2 Applier satisfying server.Applier.
func NewApplier(cfg *config.Config, client *mihomo.Client) *Applier {
	return &Applier{cfg: cfg, client: client}
}

// Apply implements server.Applier for HTTP POST /api/apply.
func (a *Applier) Apply(ctx context.Context) (string, error) {
	res, err := a.Run(ctx, ApplyOptions{DryRun: false, Reload: true})
	if err != nil {
		return "", err
	}
	return res.Summary(), nil
}

// RunResult summarizes an executed overlay run.
type RunResult struct {
	Transform   *Result
	Tested      bool
	Changed     bool
	Reloaded    bool
	ClosedConns int
	DryRun      bool
}

func (r *RunResult) Summary() string {
	var parts []string
	if r.DryRun {
		parts = append(parts, fmt.Sprintf("dry-run 完成（主组: %s）", r.Transform.TargetGroup))
	} else {
		parts = append(parts, fmt.Sprintf("已注入并校验配置（主组: %s）", r.Transform.TargetGroup))
	}
	if r.Reloaded {
		parts = append(parts, "已热重载")
	}
	if r.ClosedConns > 0 {
		parts = append(parts, fmt.Sprintf("关闭旧连接 %d 条", r.ClosedConns))
	}
	return strings.Join(parts, "；")
}

// Run executes the full read -> AST transform -> mihomo -t -> backup & atomic rename -> reload pipeline.
func (a *Applier) Run(ctx context.Context, opts ApplyOptions) (*RunResult, error) {
	cfgPath := a.cfg.ConfigYAMLPath()
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", cfgPath, err)
	}

	return a.RunWithInput(ctx, raw, cfgPath, opts)
}

// RunWithInput runs the pipeline on provided raw YAML bytes targeting dstPath.
func (a *Applier) RunWithInput(ctx context.Context, raw []byte, dstPath string, opts ApplyOptions) (*RunResult, error) {
	apps, err := ReadApps(a.cfg.AppListPath())
	if err != nil {
		return nil, fmt.Errorf("read app list %s: %w", a.cfg.AppListPath(), err)
	}
	preferred := LoadPreferredNodes(a.cfg.PreferredNodesPath(), a.cfg.Overlay.PreferredNodes)

	res, err := Transform(raw, Options{
		Config:         a.cfg,
		Apps:           apps,
		PreferredNodes: preferred,
	})
	if err != nil {
		return nil, err
	}

	var mode os.FileMode = 0o644
	if st, err := os.Stat(dstPath); err == nil {
		mode = st.Mode().Perm()
	}

	tmpDir := filepath.Dir(dstPath)
	if opts.DryRun {
		tmpDir = os.TempDir()
	}
	tmpPath, cleanup, err := writeTempFile(tmpDir, ".config-*.yaml.tmp", res.YAML, mode)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	if err := KernelTestConfig(ctx, a.cfg.Mihomo.Bin, a.cfg.Mihomo.Dir, tmpPath); err != nil {
		return nil, err
	}

	changed := true
	if cur, err := os.ReadFile(dstPath); err == nil && bytes.Equal(cur, res.YAML) {
		changed = false
	}

	out := &RunResult{
		Transform: res,
		Tested:    true,
		Changed:   changed,
		DryRun:    opts.DryRun,
	}

	if opts.DryRun || (opts.SkipIfUnchanged && !changed) {
		return out, nil
	}

	if cur, err := os.ReadFile(dstPath); err == nil {
		var backupMode os.FileMode = mode
		if bst, err := os.Stat(dstPath + ".last"); err == nil {
			backupMode = bst.Mode().Perm()
		}
		if err := AtomicWriteFile(dstPath+".last", cur, backupMode); err != nil {
			return nil, fmt.Errorf("backup .last: %w", err)
		}
	}

	if err := os.Rename(tmpPath, dstPath); err != nil {
		return nil, fmt.Errorf("replace %s: %w", dstPath, err)
	}

	if opts.Reload && a.client != nil {
		if err := a.client.ReloadConfig(ctx, dstPath); err != nil {
			return out, fmt.Errorf("reload mihomo config: %w", err)
		}
		out.Reloaded = true
		out.ClosedConns = CloseStaleConns(ctx, a.client, apps)
	}

	return out, nil
}

// KernelTestConfig validates a candidate YAML file with `mihomo -t -d <dir> -f <file>`.
func KernelTestConfig(ctx context.Context, bin, workDir, configFile string) error {
	if strings.TrimSpace(bin) == "" {
		bin = "mihomo"
	}
	resolved, err := exec.LookPath(bin)
	if err != nil {
		return fmt.Errorf("mihomo binary %q not found in PATH: %w", bin, err)
	}
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	args := []string{"-t"}
	if strings.TrimSpace(workDir) != "" {
		args = append(args, "-d", workDir)
	}
	args = append(args, "-f", configFile)
	out, err := exec.CommandContext(tctx, resolved, args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("mihomo -t failed: %s", msg)
	}
	return nil
}

// CloseStaleConns closes active connections belonging to managed app processes.
func CloseStaleConns(ctx context.Context, client *mihomo.Client, apps []AppRule) int {
	if client == nil || len(apps) == 0 {
		return 0
	}
	managed := make(map[string]bool, len(apps))
	for _, a := range apps {
		if name := strings.TrimSpace(a.Name); name != "" {
			managed[name] = true
		}
	}
	conns, err := client.Connections(ctx)
	if err != nil {
		return 0
	}
	closed := 0
	for _, c := range conns {
		proc := strings.TrimSpace(c.Metadata.Process)
		if proc != "" && managed[proc] && c.ID != "" {
			if err := client.DeleteConnection(ctx, c.ID); err == nil {
				closed++
			}
		}
	}
	return closed
}

// ReadApps parses app-proxy.list entries (`!name` for direct, `name` for proxy).
func ReadApps(path string) ([]AppRule, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var apps []AppRule
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		ln := strings.TrimSpace(line)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		if strings.HasPrefix(ln, "!") {
			name := strings.TrimSpace(ln[1:])
			if name != "" {
				apps = append(apps, AppRule{Name: name, Direct: true})
			}
		} else {
			apps = append(apps, AppRule{Name: ln, Direct: false})
		}
	}
	return apps, nil
}

// LoadPreferredNodes reads preferred-nodes.txt and appends fallback items from panel.yaml without duplicates.
func LoadPreferredNodes(path string, fallback []string) []string {
	var fileItems []string
	if raw, err := os.ReadFile(path); err == nil {
		for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
			ln := strings.TrimSpace(line)
			if ln != "" && !strings.HasPrefix(ln, "#") {
				fileItems = append(fileItems, ln)
			}
		}
	}
	if len(fileItems) > 0 {
		return UniqueStrings(append(fileItems, fallback...))
	}
	return UniqueStrings(fallback)
}

func writeTempFile(dir, pattern string, content []byte, mode os.FileMode) (string, func(), error) {
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", func() {}, err
		}
	}
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", func() {}, err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", func() {}, err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", func() {}, err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return tmpName, cleanup, nil
}

// AtomicWriteFile writes content to a sibling temp file preserving mode and renames atomically.
func AtomicWriteFile(dst string, content []byte, mode os.FileMode) error {
	dir := filepath.Dir(dst)
	tmpName, cleanup, err := writeTempFile(dir, "."+filepath.Base(dst)+"-*.tmp", content, mode)
	if err != nil {
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		cleanup()
		return fmt.Errorf("replace %s: %w", dst, err)
	}
	return nil
}
