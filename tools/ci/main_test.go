package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/tools/internal/toolutil"
)

func write(t *testing.T, root, name, text string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
func TestVersionGates(t *testing.T) {
	for _, newline := range []string{"\n", "\r\n"} {
		t.Run(map[string]string{"\n": "LF", "\r\n": "CRLF"}[newline], func(t *testing.T) {
			testVersionGates(t, newline)
		})
	}
}

// testVersionGates checks that package.json is the version source on a Windows
// checkout too, whatever its line endings, and that malformed versions fail.
func testVersionGates(t *testing.T, newline string) {
	t.Helper()
	root := t.TempDir()
	write(t, root, "mygo.json", `{"name":"ArcMD","slug":"arcmd","version":"0.0.1"}`+newline)
	write(t, root, "package.json", `{"name":"arcmd","version":"2.1.8"}`+newline)
	c, err := metadata(root)
	if err != nil {
		t.Fatal(err)
	}
	if c.Version != "2.1.8" {
		t.Fatalf("version = %q, want package.json's 2.1.8", c.Version)
	}
	write(t, root, "package.json", `{"name":"arcmd","version":"0.1"}`+newline)
	if _, err := metadata(root); err == nil {
		t.Fatal("malformed package.json version accepted")
	}
	write(t, root, "package.json", `{"name":"arcmd","version":"3.0.0"}`+newline)
	if err := syncMygoVersion(root, "3.0.0"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "mygo.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"version":"3.0.0"`) {
		t.Fatalf("mygo.json not synced: %s", raw)
	}
}

// TestReleaseVersion covers the tag a release is built from: the one place a
// version is written, with the prefix v optional.
func TestReleaseVersion(t *testing.T) {
	for _, tt := range []struct {
		tag, want string
		ok        bool
	}{
		{"v2.0.0", "2.0.0", true},
		{"2.0.0", "2.0.0", true},
		{" v0.8.3 ", "0.8.3", true},
		{"v2.0.0-beta.1", "2.0.0-beta.1", true},
		{"", "", false},
		{"v2", "", false},
		{"vv2.0.0", "", false},
		{"v2.0.0/x", "", false},
		{"latest", "", false},
	} {
		got, err := releaseVersion(tt.tag)
		if tt.ok && (err != nil || got != tt.want) {
			t.Fatalf("releaseVersion(%q) = %q, %v", tt.tag, got, err)
		}
		if !tt.ok && err == nil {
			t.Fatalf("releaseVersion(%q) = %q, want an error", tt.tag, got)
		}
	}
}

func TestBuildArgs(t *testing.T) {
	for _, tt := range []struct {
		args   []string
		target string
		tag    string
		ok     bool
	}{
		{[]string{"windows/amd64"}, "windows/amd64", "", true},
		{[]string{"windows/amd64", "-version", "v2.0.0"}, "windows/amd64", "v2.0.0", true},
		{[]string{"windows/amd64", "-version=2.0.0"}, "windows/amd64", "2.0.0", true},
		{[]string{"windows/amd64", "--version", "v2.0.0"}, "windows/amd64", "v2.0.0", true},
		{[]string{"windows/amd64", "--version=v1.0.0"}, "windows/amd64", "v1.0.0", true},
		{[]string{}, "", "", false},
		{[]string{"-version", "v2.0.0"}, "", "", false},
		{[]string{"windows/amd64", "-version"}, "", "", false},
		{[]string{"windows/amd64", "-version", "v2.0.0", "-version", "v2.0.1"}, "", "", false},
		{[]string{"windows/amd64", "-debug"}, "", "", false},
	} {
		target, tag, err := buildArgs(tt.args)
		if tt.ok && (err != nil || target != tt.target || tag != tt.tag) {
			t.Fatalf("buildArgs(%q) = %q, %q, %v", tt.args, target, tag, err)
		}
		if !tt.ok && err == nil {
			t.Fatalf("buildArgs(%q) accepted", tt.args)
		}
	}
}
func TestUnsupportedBackend(t *testing.T) {
	if err := checkBackend([]string{mygo + "/internal/unsupported"}, "windows/386"); err == nil {
		t.Fatal("stub GUI backend accepted")
	}
	if err := checkBackend([]string{mygo + "/internal/windows"}, "windows/amd64"); err != nil {
		t.Fatal(err)
	}
}
func TestMissingInstaller(t *testing.T) {
	root := t.TempDir()
	write(t, root, "dist/windows-amd64/ArcMD.exe", "app")
	if _, err := collect(root, config{"ArcMD", "arcmd", "0.1.0"}, "windows/amd64"); err == nil {
		t.Fatal("missing installer accepted")
	}
	entries, err := os.ReadDir(filepath.Join(root, "dist/release"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("partial release created")
	}
}
func TestPortableResources(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{"ArcMD.exe": "app", "LICENSE": "notice", "third_party/quiet-md/LICENSE": "third-party notice", "runtime.dll": "resource", "arcmd-setup-0.1.0-amd64.exe": "installer"}
	for name, text := range files {
		write(t, root, "dist/windows-amd64/"+name, text)
	}
	names, err := collect(root, config{"ArcMD", "arcmd", "0.1.0"}, "windows/amd64")
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(filepath.Join(root, "dist/release/arcmd-0.1.0-windows-amd64.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	var got []string
	for _, f := range archive.File {
		got = append(got, f.Name)
	}
	slices.Sort(got)
	want := []string{"ArcMD.exe", "LICENSE", "runtime.dll", "third_party/quiet-md/LICENSE"}
	if !slices.Equal(got, want) {
		t.Fatalf("portable files: %q", got)
	}
	verifyChecksums(t, root, "windows-amd64", names)
}
func TestLinuxPrerelease(t *testing.T) {
	root := t.TempDir()
	write(t, root, "dist/linux-arm64/arcmd_0.2.0~beta.1_arm64.deb", "deb")
	write(t, root, "dist/linux-arm64/arcmd-0.2.0-beta-1-linux-arm64.tar.gz", "archive")
	names, err := collect(root, config{"ArcMD", "arcmd", "0.2.0-beta-1"}, "linux/arm64")
	if err != nil {
		t.Fatal(err)
	}
	verifyChecksums(t, root, "linux-arm64", names)
}
func TestEmptyDMG(t *testing.T) {
	root := t.TempDir()
	write(t, root, "dist/darwin-arm64/arcmd-0.1.0-arm64.dmg", "")
	if _, err := collect(root, config{"ArcMD", "arcmd", "0.1.0"}, "darwin/arm64"); err == nil {
		t.Fatal("empty DMG accepted")
	}
}
func verifyChecksums(t *testing.T, root, target string, names []string) {
	t.Helper()
	dir := filepath.Join(root, "dist/release")
	data, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS-"+target+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "\r") {
		t.Fatal("checksum file contains CRLF")
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != len(names) {
		t.Fatal("checksum count")
	}
	for _, line := range lines {
		hash, name, ok := strings.Cut(line, "  ")
		if !ok {
			t.Fatal(line)
		}
		expected, err := toolutil.HashFile(filepath.Join(dir, name))
		if err != nil || hash != expected {
			t.Fatalf("checksum %s: %v", name, err)
		}
	}
}

func TestUpdateFiles(t *testing.T) {
	root := t.TempDir()
	c := config{Name: "ArcMD", Slug: "arcmd", Version: "0.2.0"}
	write(t, root, "dist/darwin-arm64/arcmd-0.2.0-arm64.dmg", "dmg")
	names, err := collect(root, c, "darwin/arm64")
	if err != nil || !slices.Equal(names, []string{"arcmd-0.2.0-arm64.dmg"}) {
		t.Fatalf("an unsigned build has no update files: %v %v", names, err)
	}
	write(t, root, "dist/darwin-arm64/update-darwin-arm64.json", "{}")
	if _, err := collect(root, c, "darwin/arm64"); err == nil {
		t.Fatal("a manifest without its archive accepted")
	}
	write(t, root, "dist/darwin-arm64/arcmd-0.2.0-darwin-arm64.tar.gz", "app")
	write(t, root, "dist/darwin-arm64/arcmd-0.1.0-to-0.2.0-darwin-arm64.delta", "delta")
	names, err = collect(root, c, "darwin/arm64")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"arcmd-0.1.0-to-0.2.0-darwin-arm64.delta", "arcmd-0.2.0-arm64.dmg", "arcmd-0.2.0-darwin-arm64.tar.gz", "update-darwin-arm64.json"}
	if !slices.Equal(names, want) {
		t.Fatalf("names %v, want %v", names, want)
	}
	for _, n := range want {
		if _, err := os.Stat(filepath.Join(root, "dist/release", n)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAndroidCollect(t *testing.T) {
	root := t.TempDir()
	c := config{Name: "ArcMD", Slug: "arcmd", Version: "0.8.4"}
	write(t, root, "dist/android/arcmd-0.8.4.apk", "apk")
	write(t, root, "dist/android/arcmd-0.8.4.aab", "aab")
	names, err := collect(root, c, "android/arm64")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"arcmd-0.8.4-android-arm64.apk"}
	if !slices.Equal(names, want) {
		t.Fatalf("names %v, want %v", names, want)
	}
	if _, err := os.Stat(filepath.Join(root, "dist/release/arcmd-0.8.4-android-arm64.apk")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "dist/release/arcmd-0.8.4.aab")); !os.IsNotExist(err) {
		t.Fatalf("unexpected aab in release: %v", err)
	}
	verifyChecksums(t, root, "android-arm64", names)
}

func TestAndroidMissingOrEmptyAPK(t *testing.T) {
	c := config{Name: "ArcMD", Slug: "arcmd", Version: "0.8.4"}
	t.Run("missing", func(t *testing.T) {
		root := t.TempDir()
		if _, err := collect(root, c, "android/arm64"); err == nil {
			t.Fatal("missing APK accepted")
		}
		entries, err := os.ReadDir(filepath.Join(root, "dist/release"))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatal("partial release created")
		}
	})
	t.Run("empty", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "dist/android/arcmd-0.8.4.apk", "")
		if _, err := collect(root, c, "android/arm64"); err == nil {
			t.Fatal("empty APK accepted")
		}
		entries, err := os.ReadDir(filepath.Join(root, "dist/release"))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatal("partial release created")
		}
	})
}

func TestMygoBuildArgs(t *testing.T) {
	tests := []struct {
		name  string
		extra []string
		want  []string
	}{
		{
			name: "no extra args",
			want: []string{"run", mygo + "/cmd/mygo@v1.0.0", "build", "-platform", "darwin/arm64", "-o", "dist"},
		},
		{
			name:  "direct flags",
			extra: []string{"-sign", "-", "-skip-notarize"},
			want:  []string{"run", mygo + "/cmd/mygo@v1.0.0", "build", "-platform", "darwin/arm64", "-o", "dist", "-sign", "-", "-skip-notarize"},
		},
		{
			name:  "double dash stripped",
			extra: []string{"--", "-sign", "-", "-skip-notarize"},
			want:  []string{"run", mygo + "/cmd/mygo@v1.0.0", "build", "-platform", "darwin/arm64", "-o", "dist", "-sign", "-", "-skip-notarize"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := mygoBuildArgs("v1.0.0", "darwin/arm64", tc.extra)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("mygoBuildArgs() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestStandaloneCLIPackagingAndCollect(t *testing.T) {
	c := config{Name: "ArcMD", Slug: "arcmd", Version: "0.9.0"}

	t.Run("darwin tar.gz", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "LICENSE", "MIT License")
		write(t, root, "dist/darwin-arm64/arcmd-0.9.0-arm64.dmg", "dmg")
		fakeBin := filepath.Join(root, "fake-arcmd")
		if err := os.WriteFile(fakeBin, []byte("cli-bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		cliArchive := filepath.Join(root, "dist/darwin-arm64", cliArchiveName(c, "darwin", "darwin-arm64"))
		if err := packageStandaloneCLIArchive(cliArchive, "darwin", fakeBin, "arcmd", filepath.Join(root, "LICENSE")); err != nil {
			t.Fatalf("packageStandaloneCLIArchive darwin: %v", err)
		}
		names, err := collect(root, c, "darwin/arm64")
		if err != nil {
			t.Fatalf("collect darwin: %v", err)
		}
		want := []string{"arcmd-0.9.0-arm64.dmg", "arcmd-cli-0.9.0-darwin-arm64.tar.gz"}
		if !slices.Equal(names, want) {
			t.Fatalf("names = %v, want %v", names, want)
		}
		verifyChecksums(t, root, "darwin-arm64", names)

		// Verify tar.gz entries and executable mode.
		f, err := os.Open(filepath.Join(root, "dist/release/arcmd-cli-0.9.0-darwin-arm64.tar.gz"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		gr, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		defer gr.Close()
		tr := tar.NewReader(gr)
		seen := map[string]int64{}
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			seen[hdr.Name] = hdr.Mode
		}
		if seen["arcmd"] != 0o755 || seen["LICENSE"] != 0o644 {
			t.Fatalf("unexpected tar entries/modes: %v", seen)
		}
	})

	t.Run("windows zip and portable companion", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "LICENSE", "MIT License")
		write(t, root, "dist/windows-amd64/ArcMD.exe", "gui-app")
		write(t, root, "dist/windows-amd64/arcmd-cli.exe", "console-cli")
		write(t, root, "dist/windows-amd64/arcmd-setup-0.9.0-amd64.exe", "installer")

		cliArchive := filepath.Join(root, "dist/windows-amd64", cliArchiveName(c, "windows", "windows-amd64"))
		if err := packageStandaloneCLIArchive(
			cliArchive,
			"windows",
			filepath.Join(root, "dist/windows-amd64/arcmd-cli.exe"),
			"arcmd.exe",
			filepath.Join(root, "LICENSE"),
		); err != nil {
			t.Fatalf("packageStandaloneCLIArchive windows: %v", err)
		}

		names, err := collect(root, c, "windows/amd64")
		if err != nil {
			t.Fatalf("collect windows: %v", err)
		}
		want := []string{
			"arcmd-0.9.0-windows-amd64.zip",
			"arcmd-cli-0.9.0-windows-amd64.zip",
			"arcmd-setup-0.9.0-amd64.exe",
		}
		if !slices.Equal(names, want) {
			t.Fatalf("names = %v, want %v", names, want)
		}
		verifyChecksums(t, root, "windows-amd64", names)

		// Portable ZIP must contain arcmd-cli.exe companion, NOT the standalone CLI zip itself.
		portZip, err := zip.OpenReader(filepath.Join(root, "dist/release/arcmd-0.9.0-windows-amd64.zip"))
		if err != nil {
			t.Fatal(err)
		}
		defer portZip.Close()
		var portEntries []string
		for _, f := range portZip.File {
			portEntries = append(portEntries, f.Name)
		}
		slices.Sort(portEntries)
		if !slices.Equal(portEntries, []string{"ArcMD.exe", "arcmd-cli.exe"}) {
			t.Fatalf("unexpected portable zip contents: %v", portEntries)
		}
	})
}
