package app

import (
	"os"
	"path/filepath"
	"testing"
)

// -portable (ARCMD_PORTABLE) makes the executable's folder the portable root
// even without a "portable" file, while still reusing the running window
// unless ARCMD_MULTI_INSTANCE asks for another instance.
func TestPortableFlagEnv(t *testing.T) {
	t.Setenv("ARCMD_PORTABLE", "1")
	t.Setenv("ARCMD_MULTI_INSTANCE", "")

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	want := filepath.Dir(exe)

	dir, ok := portableRoot()
	if !ok || dir != want {
		t.Fatalf("portableRoot() = %q, %v; want %q, true", dir, ok, want)
	}
	if multiInstanceAllowed() {
		t.Fatal("ARCMD_PORTABLE should still reuse the running instance")
	}
	t.Setenv("ARCMD_MULTI_INSTANCE", "1")
	if !multiInstanceAllowed() {
		t.Fatal("ARCMD_MULTI_INSTANCE=1 should allow multiple instances")
	}
}

func TestNoPortableByDefault(t *testing.T) {
	t.Setenv("ARCMD_PORTABLE", "")
	t.Setenv("ARCMD_MULTI_INSTANCE", "")
	// The test binary's folder has no "portable" file.
	if _, ok := portableRoot(); ok {
		t.Fatal("portableRoot should be false without the flag or marker")
	}
}
