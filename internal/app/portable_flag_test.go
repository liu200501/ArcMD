package app

import (
	"os"
	"path/filepath"
	"testing"
)

// -portable (ARCMD_PORTABLE) makes the executable's folder the portable root
// and allows running beside other instances, even without a "portable" file.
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
	if !multiInstanceAllowed() {
		t.Fatal("ARCMD_PORTABLE should allow multiple instances")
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
