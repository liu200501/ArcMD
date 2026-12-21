package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Ciao1019/ArcMD/tools/internal/toolutil"
)

func overlayCommand(destination string) error {
	root, err := toolutil.Root()
	if err != nil {
		return err
	}
	dir, err := prepareOverlay(root, destination)
	if err != nil {
		return err
	}
	fmt.Println(filepath.Join(dir, "overlay.json"))
	fmt.Println(filepath.Join(dir, "bench.mod"))
	return nil
}
func prepareOverlay(root, destination string) (string, error) {
	out, err := filepath.Abs(destination)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return "", err
	}
	raw, err := toolutil.Output(root, nil, "go", "list", "-m", "-json", "github.com/egoist/mygo")
	if err != nil {
		return "", err
	}
	var module struct{ Version, Dir string }
	if err := json.Unmarshal([]byte(raw), &module); err != nil {
		return "", err
	}
	if module.Version != "v1.0.0-beta.14" {
		return "", fmt.Errorf("review the timing adapter for MyGo %s", module.Version)
	}
	moduleCopy := filepath.Join(out, "mygo-"+module.Version)
	if _, err := os.Stat(moduleCopy); os.IsNotExist(err) {
		if err := toolutil.CopyTree(module.Dir, moduleCopy); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	modfile := filepath.Join(out, "bench.mod")
	if err := toolutil.CopyFile(filepath.Join(root, "go.mod"), modfile); err != nil {
		return "", err
	}
	if err := toolutil.CopyFile(filepath.Join(root, "go.sum"), filepath.Join(out, "bench.sum")); err != nil {
		return "", err
	}
	if _, err := toolutil.Output(root, nil, "go", "mod", "edit", "-modfile", modfile, "-replace", "github.com/egoist/mygo="+moduleCopy); err != nil {
		return "", err
	}
	source := filepath.Join(moduleCopy, "ui/arcmd_perf.go")
	target := filepath.Join(out, "arcmd_perf.go")
	if err := os.WriteFile(target, []byte(timingMethods), 0o644); err != nil {
		return "", err
	}
	err = toolutil.WriteJSON(filepath.Join(out, "overlay.json"), map[string]any{"Replace": map[string]string{source: target}})
	return out, err
}

// The adapter is compiled only from the benchmark overlay.
const timingMethods = `package ui

import (
	"time"

	"github.com/egoist/mygo/internal/platform"
)

// PerfOperation dispatches the same event used by the Tester, without its
// automatic frame. The event and the frame are timed separately.
func (t *Tester) PerfOperation(action string) (time.Duration, time.Duration) {
	var ev platform.SurfaceEvent
	switch action {
	case "type":
		ev = platform.SurfaceEvent{Kind: platform.TextInput, Text: "x"}
	case "backspace":
		ev = platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.Key(KeyBackspace)}
	case "scroll":
		ev = platform.SurfaceEvent{Kind: platform.PointerScroll, X: 900, Y: 500, DY: 40, Precise: true}
	default:
		panic("unknown performance operation")
	}
	return t.perfEvent(ev, 10*time.Millisecond)
}

func (t *Tester) PerfPointer(action string, x, y float32) (time.Duration, time.Duration) {
	ev := platform.SurfaceEvent{X: float64(x), Y: float64(y)}
	switch action {
	case "press":
		ev.Kind, ev.Clicks = platform.PointerDown, 1
	case "move":
		ev.Kind = platform.PointerMove
	case "release":
		ev.Kind = platform.PointerUp
	default:
		panic("unknown pointer operation")
	}
	return t.perfEvent(ev, 16*time.Millisecond)
}

func (t *Tester) perfEvent(ev platform.SurfaceEvent, advance time.Duration) (time.Duration, time.Duration) {
	t.now = t.now.Add(advance)
	t.h.clock = t.now
	start := time.Now()
	t.e.event(ev)
	step := time.Since(start)
	return step, t.PerfFrame()
}

// PerfFrame runs exactly one retained frame at the benchmark clock time.
func (t *Tester) PerfFrame() time.Duration {
	start := time.Now()
	t.frameAt(t.now)
	return time.Since(start)
}
`
