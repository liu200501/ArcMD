// ArcMD is a Markdown editor in the manner of Arc and Zen, drawn in native
// UI by MyGo.
//
//	go run ./cmd/arcmd
//	go run ./cmd/arcmd ask -space Work "why was the release delayed?"
package main

import (
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/app"
	"github.com/Ciao1019/ArcMD/internal/cli"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/sysproxy"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
)

func main() {
	if runtime.GOOS == "android" || os.Getenv("ARCMD_PHONE_PREVIEW") == "1" {
		if err := app.RunPhone(); err != nil {
			fatalStartup("", "phone", err)
		}
		return
	}
	sysproxy.Install()
	agent.UserAgent = "ArcMD/" + app.Version
	// -portable keeps all data in the executable's own folder, as a portable
	// copy on a removable drive would. Later launches still hand their
	// command line to the running window instead of opening a new one.
	args := os.Args[1:]
	args, portable := stripPortableFlag(args)
	if portable {
		os.Setenv("ARCMD_PORTABLE", "1")
	}
	// ARCMD_HOME keeps a development run's settings and spaces in one
	// folder, away from the user's own.
	cfg, err := cli.ResolveConfig()
	if err != nil {
		fatalStartup("", "config", err)
	}
	if len(args) > 0 {
		if code, handled := cli.DispatchDesktop(args, cfg, os.Stdin, os.Stdout, os.Stderr); handled {
			os.Exit(code)
		}
	}
	if !app.AcquireSingleInstance(cfg) {
		return
	}
	// Harvest any previous crash from crash.log + crash-session.jsonl BEFORE
	// installCrashLog reopens/truncates crash.log.
	crashEnabled := true
	if p, perr := (prefs.Store{Path: filepath.Join(cfg.ConfigDir, "prefs.json")}).Load(); perr == nil && p != nil {
		crashEnabled = !p.CrashReportDisabled
	}
	_ = telemetry.HarvestPreviousCrash(cfg.ConfigDir, app.Version, crashEnabled, time.Now())
	_ = installCrashLog(cfg.ConfigDir)
	cfg.StartupGuard = true
	a, err := app.New(cfg)
	if err != nil {
		fatalStartup(cfg.ConfigDir, "startup", err)
	}
	if err := a.Run(); err != nil {
		fatalStartup(cfg.ConfigDir, "run", err)
	}
}

// stripPortableFlag removes a -portable / --portable argument and reports
// whether it was there.
func stripPortableFlag(args []string) ([]string, bool) {
	out := args[:0]
	found := false
	for _, a := range args {
		if a == "-portable" || a == "--portable" {
			found = true
			continue
		}
		out = append(out, a)
	}
	return out, found
}
