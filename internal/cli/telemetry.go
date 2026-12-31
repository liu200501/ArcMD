package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/app"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
)

func openCLITelemetry(cfg app.Config) (*telemetry.Recorder, bool) {
	if cfg.ConfigDir == "" || telemetry.EnvDisabled() {
		return nil, false
	}
	p, err := (prefs.Store{Path: filepath.Join(cfg.ConfigDir, "prefs.json")}).Load()
	if err != nil {
		p = &prefs.Prefs{Version: prefs.CurrentVersion}
	}
	if p.TelemetryDisabled || !p.TelemetryOptIn {
		return nil, false
	}
	_, spacesErr := os.Stat(filepath.Join(cfg.ConfigDir, "spaces.json"))
	loc := p.Language
	if loc == "" {
		loc = i18n.Language()
	}
	rec := telemetry.Open(telemetry.Options{
		ConfigDir:     cfg.ConfigDir,
		AppVersion:    app.Version,
		Locale:        loc,
		UpdateMode:    telemetry.UpdateModeOther,
		Enabled:       true,
		IsDevBuild:    telemetry.IsDevCLI(),
		ExistingState: spacesErr == nil,
	})
	return rec, true
}

func cliSkipsTelemetry(cmdName string, subArgs []string) bool {
	switch strings.ToLower(strings.TrimSpace(cmdName)) {
	case "", "telemetry", "help", "-h", "--help", "version", "-v", "--version", "completion", "schema":
		return true
	}
	for _, raw := range subArgs {
		a := strings.ToLower(strings.TrimSpace(raw))
		switch a {
		case "-h", "--help", "--dry-run", "-dry-run", "dry-run", "dry_run", "--dry_run", "-dry_run":
			return true
		}
		if k, v, ok := strings.Cut(strings.TrimLeft(a, "-"), "="); ok && (k == "dry-run" || k == "dry_run") {
			if v != "false" && v != "0" && v != "no" {
				return true
			}
		}
	}
	return false
}

func startCLITelemetry(cfg app.Config, cmdName string, subArgs []string, stderr io.Writer) func() {
	if cliSkipsTelemetry(cmdName, subArgs) {
		return func() {}
	}
	rec, ok := openCLITelemetry(cfg)
	if !ok || rec == nil {
		return func() {}
	}
	if stderr != nil && telemetry.MarkCLINoticeShown(cfg.ConfigDir) {
		fmt.Fprintln(stderr, `ArcMD collects anonymous usage statistics (no document content, titles, or paths). Run "arcmd telemetry status" to inspect or "arcmd telemetry off" to disable.`)
	}
	rec.RecordLaunch("cli")
	_ = rec.Save()
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), telemetry.CLIFlushTimeout)
		defer cancel()
		_ = rec.FlushUsage(ctx, false)
	}
}

func recordOfflineClipperTelemetry(cfg app.Config) {
	rec, ok := openCLITelemetry(cfg)
	if !ok || rec == nil {
		return
	}
	rec.Inc(telemetry.FeatClipperSave)
	_ = rec.Save()
}

func runTelemetryCLI(args []string, cfg app.Config, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runTelemetryStatus(nil, cfg, stdout, stderr)
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "-h", "--help", "help":
		if spec, ok := findCommand("telemetry"); ok {
			formatCommandHelp(stdout, spec)
			return 0
		}
		fmt.Fprintln(stdout, "Usage: arcmd telemetry <status|off> [--json] [--all]")
		return 0
	case "status":
		return runTelemetryStatus(args[1:], cfg, stdout, stderr)
	case "off", "disable":
		return runTelemetryOff(args[1:], cfg, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "arcmd telemetry: unknown subcommand %q (expected status or off)\n", args[0])
		return 2
	}
}

func offlineTelemetryStatus(cfg app.Config) map[string]any {
	store := prefs.Store{Path: filepath.Join(cfg.ConfigDir, "prefs.json")}
	p, err := store.Load()
	if err != nil {
		p = &prefs.Prefs{Version: prefs.CurrentVersion}
	}
	envDis := telemetry.EnvDisabled()
	usageOn := p.TelemetryOptIn && !p.TelemetryDisabled && !envDis
	crashOn := p.CrashReportOptIn && !p.CrashReportDisabled && !envDis
	autoCheckOn := !p.NoAutoCheckUpdate
	loc := p.Language
	if loc == "" {
		loc = i18n.Language()
	}
	rec := telemetry.Open(telemetry.Options{
		ConfigDir:  cfg.ConfigDir,
		AppVersion: app.Version,
		Locale:     loc,
		UpdateMode: telemetry.UpdateModeOther,
		Enabled:    usageOn,
		IsDevBuild: telemetry.IsDevCLI(),
	})
	return map[string]any{
		"usage_enabled":      usageOn,
		"crash_enabled":      crashOn,
		"auto_check_enabled": autoCheckOn,
		"env_disabled":       envDis,
		"retired":            rec.IsRetired(),
		"preview_json":       rec.PeekPreviewJSON(),
	}
}

func offlineTelemetryOff(cfg app.Config, includeAutoCheck bool) (map[string]any, error) {
	store := prefs.Store{Path: filepath.Join(cfg.ConfigDir, "prefs.json")}
	p, err := store.Load()
	if err != nil {
		return nil, err
	}
	usageWasOn := p.TelemetryOptIn && !p.TelemetryDisabled
	loc := p.Language
	if loc == "" {
		loc = i18n.Language()
	}
	rec := telemetry.Open(telemetry.Options{
		ConfigDir:  cfg.ConfigDir,
		AppVersion: app.Version,
		Locale:     loc,
		UpdateMode: telemetry.UpdateModeOther,
		Enabled:    usageWasOn,
		IsDevBuild: telemetry.IsDevCLI(),
	})
	var age string
	if usageWasOn {
		age = rec.InstallAgeBucket()
	}
	p.TelemetryOptIn = false
	p.TelemetryDisabled = true
	p.CrashReportOptIn = false
	p.CrashReportDisabled = true
	if includeAutoCheck {
		p.NoAutoCheckUpdate = true
	}
	if err := store.Save(p); err != nil {
		return nil, err
	}
	rec.SetEnabled(false)
	_ = telemetry.DisableCrash(cfg.ConfigDir)
	if usageWasOn {
		ctx, cancel := context.WithTimeout(context.Background(), telemetry.CLIFlushTimeout)
		defer cancel()
		rec.SendOptout(ctx, telemetry.OptoutToggleUsage, age, false)
	}
	return offlineTelemetryStatus(cfg), nil
}

func runTelemetryStatus(args []string, cfg app.Config, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("telemetry status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "output structured JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	res, live, err := app.TryLiveControl(context.Background(), cfg, app.ControlRequest{
		Action: "telemetry.status",
	})
	if err != nil {
		fmt.Fprintln(stderr, "arcmd telemetry status:", err)
		return 1
	}
	if !live {
		res = offlineTelemetryStatus(cfg)
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"live": live, "status": res})
		return 0
	}
	m, _ := res.(map[string]any)
	onOff := func(key string) string {
		if b, _ := m[key].(bool); b {
			return "on"
		}
		return "off"
	}
	fmt.Fprintf(stdout, "Usage statistics:            %s\n", onOff("usage_enabled"))
	fmt.Fprintf(stdout, "Crash reports:               %s\n", onOff("crash_enabled"))
	fmt.Fprintf(stdout, "Auto-check updates (ping):   %s\n", onOff("auto_check_enabled"))
	if envDis, _ := m["env_disabled"].(bool); envDis {
		fmt.Fprintln(stdout, "Environment override:        disabled (ARCMD_TELEMETRY=off / DO_NOT_TRACK=1 / CI)")
	}
	if retired, _ := m["retired"].(bool); retired {
		fmt.Fprintln(stdout, "Version status:              retired by server (410)")
	}
	if preview, _ := m["preview_json"].(string); strings.TrimSpace(preview) != "" {
		fmt.Fprintln(stdout, "\nPending usage JSON (exact wire payload):")
		fmt.Fprintln(stdout, preview)
	}
	return 0
}

func runTelemetryOff(args []string, cfg app.Config, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("telemetry off", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "output structured JSON")
	includeAll := fs.Bool("all", false, "also disable automatic update checks (stops daily ID-less active ping)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	params, _ := json.Marshal(map[string]any{"include_auto_check": *includeAll})
	res, live, err := app.TryLiveControl(context.Background(), cfg, app.ControlRequest{
		Action: "telemetry.off",
		Params: params,
	})
	if err != nil {
		fmt.Fprintln(stderr, "arcmd telemetry off:", err)
		return 1
	}
	if !live {
		res, err = offlineTelemetryOff(cfg, *includeAll)
		if err != nil {
			fmt.Fprintln(stderr, "arcmd telemetry off:", err)
			return 1
		}
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"live": live, "status": res})
		return 0
	}
	fmt.Fprintln(stdout, "Anonymous usage statistics and crash reports have been disabled, and local telemetry IDs/caches have been removed.")
	if *includeAll {
		fmt.Fprintln(stdout, "Automatic update checks (and daily ID-less active ping) have also been disabled.")
	} else {
		fmt.Fprintln(stdout, `Note: daily ID-less active ping follows "Check for Updates Automatically". Pass --all or disable it in Settings to stop pings as well.`)
	}
	return 0
}
