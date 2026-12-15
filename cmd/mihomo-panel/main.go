package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"github.com/connectedGraph/mihomo-web-panel/internal/guard"
	"github.com/connectedGraph/mihomo-web-panel/internal/initcfg"
	"github.com/connectedGraph/mihomo-web-panel/internal/migrate"
	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
	"github.com/connectedGraph/mihomo-web-panel/internal/overlay"
	"github.com/connectedGraph/mihomo-web-panel/internal/server"
	"github.com/connectedGraph/mihomo-web-panel/internal/subscription"
	"github.com/connectedGraph/mihomo-web-panel/internal/sysservice"
	"github.com/connectedGraph/mihomo-web-panel/web"
)

var (
	version = "2.0.0-dev"
	commit  = "local"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("[mihomo-panel] ")

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "serve":
		if err := runServe(os.Args[2:]); err != nil {
			log.Fatalf("serve failed: %v", err)
		}
	case "guard":
		if err := runGuard(os.Args[2:]); err != nil {
			log.Fatalf("guard failed: %v", err)
		}
	case "apply":
		if err := runApply(os.Args[2:]); err != nil {
			log.Fatalf("apply failed: %v", err)
		}
	case "update":
		if err := runUpdate(os.Args[2:]); err != nil {
			log.Fatalf("update failed: %v", err)
		}
	case "migrate":
		if err := runMigrate(os.Args[2:]); err != nil {
			log.Fatalf("migrate failed: %v", err)
		}
	case "init":
		if err := runInit(os.Args[2:]); err != nil {
			log.Fatalf("init failed: %v", err)
		}
	case "service":
		if err := runService(os.Args[2:]); err != nil {
			log.Fatalf("service failed: %v", err)
		}
	case "version", "-v", "--version":
		fmt.Printf("mihomo-panel %s (%s)\n", version, commit)
	case "-h", "--help", "help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", os.Args[1])
		printUsage()
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `mihomo-panel - mihomo per-app proxy & guard control plane

Usage:
  mihomo-panel serve   [--config panel.yaml] [--listen 127.0.0.1:9091] [--web-dir path] [--with-guard]
  mihomo-panel guard   [--config panel.yaml] [--once]
  mihomo-panel apply   [--config panel.yaml] [--input config.yaml] [--dry-run] [--no-reload] [--print]
  mihomo-panel update  [--config panel.yaml] [--dry-run] [--no-reload]
  mihomo-panel init    [--config panel.yaml] [--dir /etc/mihomo] [--yes] [--force] [--dry-run]
  mihomo-panel service install   [--config panel.yaml] [--user-mode] [--system] [--no-guard] [--no-timer]
  mihomo-panel service uninstall [--config panel.yaml] [--user-mode] [--system]
  mihomo-panel service status    [--config panel.yaml] [--user-mode] [--system]
  mihomo-panel migrate --from etc/config.py [--guard-conf etc/guard.conf] [--out panel.yaml]
  mihomo-panel version`)
}

func runServe(args []string) error {
	fsFlags := flag.NewFlagSet("serve", flag.ContinueOnError)
	cfgPath := fsFlags.String("config", "", "path to panel.yaml")
	listenOverride := fsFlags.String("listen", "", "override server.listen (host:port)")
	webDir := fsFlags.String("web-dir", os.Getenv("MWP_WEB_DIR"), "serve frontend assets from directory instead of embedded dist")
	withGuard := fsFlags.Bool("with-guard", false, "run built-in guard v2 loop inside serve process")
	if err := fsFlags.Parse(args); err != nil {
		return err
	}

	if strings.TrimSpace(*listenOverride) != "" {
		_ = os.Setenv("MWP_SERVER_LISTEN", strings.TrimSpace(*listenOverride))
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}

	webFS, webDesc, err := resolveWebFS(*webDir)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := mihomo.NewClient(cfg.Mihomo.Controller, cfg.Mihomo.Secret)
	tracker := mihomo.NewTrafficTracker(client)
	go tracker.Run(ctx)

	hub := mihomo.NewStreamHub(client)
	go hub.Run(ctx)

	var guardEng *guard.Engine
	if *withGuard && cfg.Guard.Enabled {
		guardEng = guard.NewEngine(guard.Options{
			Config: cfg,
			Ctrl:   client,
			OnChange: func(snap guard.Snapshot) {
				hub.Broadcast("guard", snap)
			},
		})
		go guardEng.Run(ctx)
	}

	applier := overlay.NewApplier(cfg, client)

	srv := server.New(server.Options{
		Config:  cfg,
		Client:  client,
		Tracker: tracker,
		Hub:     hub,
		Guard:   guardEng,
		WebFS:   webFS,
		Applier: applier,
	})

	httpSrv := &http.Server{
		Addr:              cfg.Server.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("listening on http://%s  controller=%s  web=%s",
			cfg.Server.Listen, cfg.Mihomo.Controller, webDesc)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Println("shutting down...")
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutCtx)
	}
}

func resolveWebFS(dir string) (fs.FS, string, error) {
	dir = strings.TrimSpace(dir)
	if dir != "" {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			return nil, "", fmt.Errorf("invalid web-dir %q", dir)
		}
		return os.DirFS(dir), "dir:" + dir, nil
	}
	sub, err := fs.Sub(web.DistFS, "dist")
	if err != nil {
		return nil, "", fmt.Errorf("embedded web/dist unavailable: %w", err)
	}
	return sub, "embedded:web/dist", nil
}

func runApply(args []string) error {
	fsFlags := flag.NewFlagSet("apply", flag.ContinueOnError)
	cfgPath := fsFlags.String("config", "", "path to panel.yaml")
	inputPath := fsFlags.String("input", "", "optional raw YAML path to test instead of mihomo config.yaml")
	dryRun := fsFlags.Bool("dry-run", false, "transform and run mihomo -t without overwriting config.yaml or reloading")
	noReload := fsFlags.Bool("no-reload", false, "skip controller hot-reload after writing config.yaml")
	printYAML := fsFlags.Bool("print", false, "print transformed YAML to stdout")
	if err := fsFlags.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	client := mihomo.NewClient(cfg.Mihomo.Controller, cfg.Mihomo.Secret)
	applier := overlay.NewApplier(cfg, client)
	opts := overlay.ApplyOptions{
		DryRun: *dryRun,
		Reload: !*dryRun && !*noReload,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	var res *overlay.RunResult
	if src := strings.TrimSpace(*inputPath); src != "" {
		raw, err := os.ReadFile(src)
		if err != nil {
			return fmt.Errorf("read %s: %w", src, err)
		}
		res, err = applier.RunWithInput(ctx, raw, cfg.ConfigYAMLPath(), opts)
		if err != nil {
			return err
		}
	} else {
		res, err = applier.Run(ctx, opts)
		if err != nil {
			return err
		}
	}

	for _, w := range res.Transform.Warnings {
		fmt.Fprintf(os.Stderr, "WARN: %s\n", w)
	}
	if *printYAML {
		_, _ = os.Stdout.Write(res.Transform.YAML)
	} else {
		fmt.Println(res.Summary())
	}
	return nil
}

func runUpdate(args []string) error {
	fsFlags := flag.NewFlagSet("update", flag.ContinueOnError)
	cfgPath := fsFlags.String("config", "", "path to panel.yaml")
	dryRun := fsFlags.Bool("dry-run", false, "fetch and validate subscription without writing config.yaml")
	noReload := fsFlags.Bool("no-reload", false, "skip controller hot-reload after updating")
	if err := fsFlags.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	client := mihomo.NewClient(cfg.Mihomo.Controller, cfg.Mihomo.Secret)
	updater := subscription.NewUpdater(cfg, client)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	res, err := updater.Update(ctx, subscription.UpdateOptions{
		DryRun: *dryRun,
		Reload: !*dryRun && !*noReload,
	})
	if err != nil {
		return err
	}
	for _, w := range res.Run.Transform.Warnings {
		fmt.Fprintf(os.Stderr, "WARN: %s\n", w)
	}
	fmt.Println(res.Summary())
	return nil
}

func runMigrate(args []string) error {
	fsFlags := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fromPy := fsFlags.String("from", "", "path to legacy etc/config.py")
	guardConf := fsFlags.String("guard-conf", "", "optional path to legacy guard.conf")
	outPath := fsFlags.String("out", "", "output panel.yaml path (default: stdout)")
	if err := fsFlags.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*fromPy) == "" {
		return errors.New("--from <etc/config.py> is required")
	}

	rep, err := migrate.FromFiles(*fromPy, *guardConf)
	if err != nil {
		return err
	}

	dst := strings.TrimSpace(*outPath)
	if dst == "" || dst == "-" {
		_, _ = os.Stdout.Write(rep.YAML)
	} else {
		if err := overlay.AtomicWriteFile(dst, rep.YAML, 0o600); err != nil {
			return err
		}
		fmt.Printf("已迁移 %d 项配置至 %s\n", len(rep.MigratedFields), dst)
	}
	for _, w := range rep.Warnings {
		fmt.Fprintf(os.Stderr, "WARN: %s\n", w)
	}
	return nil
}

func runGuard(args []string) error {
	fsFlags := flag.NewFlagSet("guard", flag.ContinueOnError)
	cfgPath := fsFlags.String("config", "", "path to panel.yaml")
	once := fsFlags.Bool("once", false, "run a single guard evaluation step and exit")
	if err := fsFlags.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	client := mihomo.NewClient(cfg.Mihomo.Controller, cfg.Mihomo.Secret)
	eng := guard.NewEngine(guard.Options{
		Config: cfg,
		Ctrl:   client,
		OnChange: func(snap guard.Snapshot) {
			log.Printf("guard state=%s node=%s reason=%s", snap.State, snap.Node, snap.Reason)
		},
	})

	if *once {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		snap := eng.Step(ctx)
		log.Printf("guard check done: state=%s node=%s reason=%s", snap.State, snap.Node, snap.Reason)
		return nil
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("starting guard v2 loop (interval=%ds probe=%s)", cfg.Guard.IntervalSec, cfg.Guard.ProbeURL)
	eng.Run(ctx)
	return nil
}

func runInit(args []string) error {
	fsFlags := flag.NewFlagSet("init", flag.ContinueOnError)
	cfgPath := fsFlags.String("config", "", "panel.yaml destination path")
	dir := fsFlags.String("dir", "", "explicit mihomo working directory (-d)")
	bin := fsFlags.String("bin", "", "explicit mihomo binary name or path")
	yes := fsFlags.Bool("yes", false, "write without asking for confirmation")
	force := fsFlags.Bool("force", false, "overwrite existing panel.yaml values with detected values")
	dryRun := fsFlags.Bool("dry-run", false, "print the plan without writing files")
	if err := fsFlags.Parse(args); err != nil {
		return err
	}

	opts := initcfg.Options{
		Dir:        *dir,
		Bin:        *bin,
		ConfigPath: *cfgPath,
		Yes:        *yes,
		Force:      *force,
		DryRun:     *dryRun,
	}
	disc := initcfg.Discover(opts)
	// Preview discovery before writing so users can confirm.
	if !*yes && !*dryRun && initcfg.IsInteractive() {
		fmt.Print(initcfg.RenderSummary(disc, config.Default(), *cfgPath))
		fmt.Print("确认写入 panel.yaml？[Y/n] ")
		var answer string
		_, _ = fmt.Scanln(&answer)
		answer = strings.ToLower(strings.TrimSpace(answer))
		if answer == "n" || answer == "no" {
			return errors.New("已取消")
		}
	}

	res, err := initcfg.Run(opts)
	if err != nil {
		return err
	}
	fmt.Print(res.Summary)
	if res.BackupPath != "" {
		fmt.Printf("  已备份旧配置  %s\n", res.BackupPath)
	}
	if res.Wrote {
		fmt.Printf("已写入 %s\n", res.PanelPath)
		for _, f := range res.CreatedFiles {
			fmt.Printf("已初始化 %s\n", f)
		}
		fmt.Println("下一步：mihomo-panel service install")
	} else {
		fmt.Println("dry-run：未写入任何文件")
	}
	return nil
}

func runService(args []string) error {
	if len(args) < 1 {
		return errors.New("用法：mihomo-panel service install|uninstall|status [选项]")
	}
	action := args[0]
	fsFlags := flag.NewFlagSet("service "+action, flag.ContinueOnError)
	cfgPath := fsFlags.String("config", "", "path to panel.yaml")
	userMode := fsFlags.Bool("user-mode", false, "Linux: install systemd --user units instead of system units")
	system := fsFlags.Bool("system", false, "macOS: install a LaunchDaemon (system-wide) instead of a LaunchAgent")
	serviceUser := fsFlags.String("service-user", "", "account to run the service as (default: current/sudo user)")
	noGuard := fsFlags.Bool("no-guard", false, "do not embed the guard loop in the panel service")
	noTimer := fsFlags.Bool("no-timer", false, "do not install the daily subscription update timer")
	if err := fsFlags.Parse(args[1:]); err != nil {
		return err
	}
	opts := sysservice.Options{
		ConfigPath: *cfgPath,
		User:       *serviceUser,
		WithGuard:  !*noGuard,
		WithTimer:  !*noTimer,
		UserMode:   *userMode,
		System:     *system,
		Out:        os.Stdout,
	}
	switch action {
	case "install":
		target, err := sysservice.Install(opts)
		if err != nil {
			return err
		}
		fmt.Printf("服务已安装：%s\n", target.PanelURL)
		fmt.Println("查看状态：mihomo-panel service status")
		return nil
	case "uninstall":
		return sysservice.Uninstall(opts)
	case "status":
		st, err := sysservice.Status(opts)
		if err != nil {
			return err
		}
		fmt.Print(sysservice.RenderStatus(st))
		return nil
	default:
		return fmt.Errorf("未知 service 动作：%s（支持 install/uninstall/status）", action)
	}
}
