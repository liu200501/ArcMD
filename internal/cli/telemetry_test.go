package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/app"
	"github.com/Ciao1019/ArcMD/internal/prefs"
)

func clearCLITelemetryEnv(t *testing.T) {
	t.Helper()
	t.Setenv("ARCMD_TELEMETRY", "")
	t.Setenv("DO_NOT_TRACK", "")
	t.Setenv("CI", "")
	t.Setenv("ARCMD_HOME", "")
	t.Setenv("ARCMD_TELEMETRY_URL", "")
}

func TestCLITelemetryStatusOffAndFirstRunNotice(t *testing.T) {
	clearCLITelemetryEnv(t)
	dir := t.TempDir()
	cfg := app.Config{
		ConfigDir:    filepath.Join(dir, "config"),
		DocumentsDir: filepath.Join(dir, "spaces"),
	}

	// Default: usage and crash reporting are opt-in and off. A regular CLI run
	// must not print a telemetry notice or create telemetry.json.
	var out1, err1 bytes.Buffer
	code, handled := dispatchCLI([]string{"spaces"}, cfg, strings.NewReader(""), &out1, &err1)
	if !handled || code != 0 {
		t.Fatalf("first spaces failed: handled=%v code=%d stderr=%s", handled, code, err1.String())
	}
	if strings.Contains(err1.String(), "arcmd telemetry off") {
		t.Fatalf("expected no CLI telemetry notice while telemetry is off by default, got %q", err1.String())
	}
	if _, err := os.Stat(filepath.Join(cfg.ConfigDir, "telemetry.json")); !os.IsNotExist(err) {
		t.Fatalf("expected no telemetry.json created by default, stat err=%v", err)
	}

	// `arcmd telemetry status --json` reflects the opt-in defaults.
	var stOut, stErr bytes.Buffer
	code, handled = dispatchCLI([]string{"telemetry", "status", "--json"}, cfg, strings.NewReader(""), &stOut, &stErr)
	if !handled || code != 0 {
		t.Fatalf("telemetry status failed: code=%d stderr=%s", code, stErr.String())
	}
	var stResp struct {
		Status struct {
			UsageEnabled     bool   `json:"usage_enabled"`
			CrashEnabled     bool   `json:"crash_enabled"`
			AutoCheckEnabled bool   `json:"auto_check_enabled"`
			PreviewJSON      string `json:"preview_json"`
		} `json:"status"`
	}
	if err := json.Unmarshal(stOut.Bytes(), &stResp); err != nil {
		t.Fatalf("unmarshal status JSON: %v\n%s", err, stOut.String())
	}
	if stResp.Status.UsageEnabled || stResp.Status.CrashEnabled || !stResp.Status.AutoCheckEnabled {
		t.Fatalf("expected usage and crash off by default with auto-check on: %+v", stResp.Status)
	}
	if stResp.Status.PreviewJSON != "{}" {
		t.Fatalf("expected empty preview while telemetry is off, got %q", stResp.Status.PreviewJSON)
	}

	// After the user explicitly opts in through prefs, the first regular CLI
	// invocation prints the one-time notice and records launch_cli.
	store := prefs.Store{Path: filepath.Join(cfg.ConfigDir, "prefs.json")}
	p, err := store.Load()
	if err != nil {
		t.Fatalf("load prefs: %v", err)
	}
	p.TelemetryOptIn = true
	p.CrashReportOptIn = true
	if err := store.Save(p); err != nil {
		t.Fatalf("save prefs: %v", err)
	}

	var out2, err2 bytes.Buffer
	code, handled = dispatchCLI([]string{"spaces"}, cfg, strings.NewReader(""), &out2, &err2)
	if !handled || code != 0 {
		t.Fatalf("opted-in spaces failed: handled=%v code=%d stderr=%s", handled, code, err2.String())
	}
	if !strings.Contains(err2.String(), "arcmd telemetry off") {
		t.Fatalf("expected one-time CLI telemetry notice on stderr after opt-in, got %q", err2.String())
	}

	// Second regular CLI invocation must NOT repeat the notice.
	var out3, err3 bytes.Buffer
	code, handled = dispatchCLI([]string{"spaces"}, cfg, strings.NewReader(""), &out3, &err3)
	if !handled || code != 0 {
		t.Fatalf("second spaces failed: handled=%v code=%d stderr=%s", handled, code, err3.String())
	}
	if strings.Contains(err3.String(), "arcmd telemetry off") {
		t.Fatalf("expected CLI telemetry notice only once, got again: %q", err3.String())
	}

	// `arcmd telemetry status --json` reflects usage enabled and CLI launch recorded.
	var stOut2, stErr2 bytes.Buffer
	code, handled = dispatchCLI([]string{"telemetry", "status", "--json"}, cfg, strings.NewReader(""), &stOut2, &stErr2)
	if !handled || code != 0 {
		t.Fatalf("telemetry status failed: code=%d stderr=%s", code, stErr2.String())
	}
	stResp.Status.PreviewJSON = ""
	if err := json.Unmarshal(stOut2.Bytes(), &stResp); err != nil {
		t.Fatalf("unmarshal status JSON: %v\n%s", err, stOut2.String())
	}
	if !stResp.Status.UsageEnabled || !stResp.Status.CrashEnabled || !stResp.Status.AutoCheckEnabled {
		t.Fatalf("expected all telemetry toggles enabled after opt-in: %+v", stResp.Status)
	}
	if !strings.Contains(stResp.Status.PreviewJSON, `"cli"`) {
		t.Fatalf("expected preview JSON to contain cli launch bucket, got:\n%s", stResp.Status.PreviewJSON)
	}

	// `arcmd telemetry off --all` disables usage, crash, and auto-check and removes telemetry.json.
	var offOut, offErr bytes.Buffer
	code, handled = dispatchCLI([]string{"telemetry", "off", "--all"}, cfg, strings.NewReader(""), &offOut, &offErr)
	if !handled || code != 0 {
		t.Fatalf("telemetry off failed: code=%d stderr=%s", code, offErr.String())
	}
	if _, err := os.Stat(filepath.Join(cfg.ConfigDir, "telemetry.json")); !os.IsNotExist(err) {
		t.Fatalf("expected telemetry.json removed after telemetry off, stat err=%v", err)
	}
	p, err = (prefs.Store{Path: filepath.Join(cfg.ConfigDir, "prefs.json")}).Load()
	if err != nil {
		t.Fatalf("load prefs: %v", err)
	}
	if !p.TelemetryDisabled || !p.CrashReportDisabled || !p.NoAutoCheckUpdate || p.TelemetryOptIn || p.CrashReportOptIn {
		t.Fatalf("expected prefs updated to disabled: %+v", p)
	}
}

func TestCLITelemetryEnvDisabledSuppressesNoticeAndFile(t *testing.T) {
	clearCLITelemetryEnv(t)
	t.Setenv("ARCMD_TELEMETRY", "off")

	dir := t.TempDir()
	cfg := app.Config{
		ConfigDir:    filepath.Join(dir, "config"),
		DocumentsDir: filepath.Join(dir, "spaces"),
	}
	var out, errBuf bytes.Buffer
	code, handled := dispatchCLI([]string{"spaces"}, cfg, strings.NewReader(""), &out, &errBuf)
	if !handled || code != 0 {
		t.Fatalf("spaces failed: code=%d stderr=%s", code, errBuf.String())
	}
	if strings.Contains(errBuf.String(), "arcmd telemetry off") {
		t.Fatalf("expected no notice when ARCMD_TELEMETRY=off, got %q", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(cfg.ConfigDir, "telemetry.json")); !os.IsNotExist(err) {
		t.Fatalf("expected no telemetry.json created when ARCMD_TELEMETRY=off, stat err=%v", err)
	}
}

func TestCLITelemetryOfflineFreshConfigDoesNotCreateSpaces(t *testing.T) {
	clearCLITelemetryEnv(t)
	dir := t.TempDir()
	cfg := app.Config{
		ConfigDir:    filepath.Join(dir, "config"),
		DocumentsDir: filepath.Join(dir, "spaces"),
	}

	// Offline `arcmd telemetry status` on a brand-new ConfigDir must be strictly read-only:
	// no spaces.json, no telemetry.json, and no DocumentsDir/Welcome.md created.
	var stOut, stErr bytes.Buffer
	code, handled := dispatchCLI([]string{"telemetry", "status", "--json"}, cfg, strings.NewReader(""), &stOut, &stErr)
	if !handled || code != 0 {
		t.Fatalf("telemetry status failed: code=%d stderr=%s", code, stErr.String())
	}
	var stResp struct {
		Live   bool `json:"live"`
		Status struct {
			UsageEnabled     bool   `json:"usage_enabled"`
			CrashEnabled     bool   `json:"crash_enabled"`
			AutoCheckEnabled bool   `json:"auto_check_enabled"`
			PreviewJSON      string `json:"preview_json"`
		} `json:"status"`
	}
	if err := json.Unmarshal(stOut.Bytes(), &stResp); err != nil {
		t.Fatalf("unmarshal status JSON: %v\n%s", err, stOut.String())
	}
	if stResp.Live {
		t.Fatal("expected offline status (live=false)")
	}
	if stResp.Status.UsageEnabled || stResp.Status.CrashEnabled || !stResp.Status.AutoCheckEnabled {
		t.Fatalf("unexpected default status (usage/crash should be opt-in and off): %+v", stResp.Status)
	}
	if stResp.Status.PreviewJSON != "{}" {
		t.Fatalf("expected empty preview on fresh dir, got %q", stResp.Status.PreviewJSON)
	}
	for _, path := range []string{
		filepath.Join(cfg.ConfigDir, "spaces.json"),
		filepath.Join(cfg.ConfigDir, "telemetry.json"),
		cfg.DocumentsDir,
	} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("read-only telemetry status must not create %s (stat err=%v)", path, err)
		}
	}

	// Offline `arcmd telemetry off --all` must update prefs without creating spaces.json or DocumentsDir.
	var offOut, offErr bytes.Buffer
	code, handled = dispatchCLI([]string{"telemetry", "off", "--all", "--json"}, cfg, strings.NewReader(""), &offOut, &offErr)
	if !handled || code != 0 {
		t.Fatalf("telemetry off failed: code=%d stderr=%s", code, offErr.String())
	}
	for _, path := range []string{
		filepath.Join(cfg.ConfigDir, "spaces.json"),
		cfg.DocumentsDir,
	} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("offline telemetry off must not create %s (stat err=%v)", path, err)
		}
	}
	p, err := (prefs.Store{Path: filepath.Join(cfg.ConfigDir, "prefs.json")}).Load()
	if err != nil {
		t.Fatalf("load prefs: %v", err)
	}
	if !p.TelemetryDisabled || !p.CrashReportDisabled || !p.NoAutoCheckUpdate {
		t.Fatalf("expected all three toggles disabled in prefs: %+v", p)
	}
}
