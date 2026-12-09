// Command ci validates versions and collects native release packages.
package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/tools/internal/toolutil"
)

const mygo = "github.com/egoist/mygo"

type config struct {
	Name    string `json:"name"`
	Slug    string `json:"slug"`
	Version string `json:"version"`
}

func metadata(root string) (config, error) {
	var c config
	if err := toolutil.ReadJSON(filepath.Join(root, "mygo.json"), &c); err != nil {
		return c, err
	}
	if !versionPattern.MatchString(c.Version) {
		return c, fmt.Errorf("mygo.json version must be X.Y.Z or X.Y.Z-prerelease")
	}
	if c.Name == "" || c.Slug == "" || strings.ContainsAny(c.Name+c.Slug, `/\`) {
		return c, fmt.Errorf("package name and slug must be nonempty filenames")
	}
	return c, nil
}

// versionPattern is a semantic version, as mygo.json and a release tag hold one.
var versionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)

// releaseVersion normalizes the tag a release is built from: the tag prefix v
// is dropped, so v2.0.0 and 2.0.0 name the same release, and anything that is
// not a version is refused before a build starts.
func releaseVersion(tag string) (string, error) {
	v := strings.TrimPrefix(strings.TrimSpace(tag), "v")
	if !versionPattern.MatchString(v) {
		return "", fmt.Errorf("release version %q must be X.Y.Z or X.Y.Z-prerelease, as the tag v2.0.0 gives 2.0.0", tag)
	}
	return v, nil
}

func checkBackend(imports []string, target string) error {
	if slices.Contains(imports, mygo+"/internal/unsupported") {
		return fmt.Errorf("%s has no MyGo native backend; refusing to package a binary that cannot open a window", target)
	}
	return nil
}

func collect(root string, c config, platform string) ([]string, error) {
	goos, goarch, ok := strings.Cut(platform, "/")
	if !ok {
		return nil, fmt.Errorf("invalid platform %q", platform)
	}
	target := goos + "-" + goarch
	build, release := filepath.Join(root, "dist", target), filepath.Join(root, "dist/release")
	if err := os.MkdirAll(release, 0o755); err != nil {
		return nil, err
	}
	var names []string
	switch goos {
	case "darwin":
		names = []string{fmt.Sprintf("%s-%s-%s.dmg", c.Slug, c.Version, goarch)}
	case "windows":
		names = []string{fmt.Sprintf("%s-setup-%s-%s.exe", c.Slug, c.Version, goarch)}
	case "linux":
		version := c.Version
		if base, pre, ok := strings.Cut(version, "-"); ok {
			version = base + "~" + strings.ReplaceAll(pre, "-", ".")
		}
		names = []string{fmt.Sprintf("%s_%s_%s.deb", c.Slug, version, goarch), fmt.Sprintf("%s-%s-%s.tar.gz", c.Slug, c.Version, target)}
	default:
		return nil, fmt.Errorf("unsupported platform %q", platform)
	}
	// A successful compiler exit is insufficient when an optional packager is absent.
	for _, name := range names {
		info, err := os.Stat(filepath.Join(build, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, fmt.Errorf("missing or empty package: %s", filepath.Join(build, name))
		}
	}
	// A build signed for updates also writes the platform's manifest, the
	// archive it names and deltas from earlier versions, which installed
	// apps download from the release.
	updates, err := updateFiles(build, c, target)
	if err != nil {
		return nil, err
	}
	for _, name := range updates {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	portable := ""
	if goos == "windows" {
		info, err := os.Stat(filepath.Join(build, c.Name+".exe"))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, fmt.Errorf("missing executable: %s.exe", c.Name)
		}
		portable = fmt.Sprintf("%s-%s-%s.zip", c.Slug, c.Version, target)
		if err := portableZIP(build, filepath.Join(release, portable), names); err != nil {
			return nil, err
		}
	}
	for _, name := range names {
		if err := toolutil.CopyFile(filepath.Join(build, name), filepath.Join(release, name)); err != nil {
			return nil, err
		}
	}
	if portable != "" {
		names = append(names, portable)
	}
	slices.Sort(names)
	var checksums strings.Builder
	for _, name := range names {
		hash, err := toolutil.HashFile(filepath.Join(release, name))
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&checksums, "%s  %s\n", hash, name)
	}
	// LF is required even on Windows: the release job verifies these on Linux.
	if err := os.WriteFile(filepath.Join(release, "SHA256SUMS-"+target+".txt"), []byte(checksums.String()), 0o644); err != nil {
		return nil, err
	}
	return names, nil
}

// updateFiles lists the update files of a build in dir: none when it was
// not signed, else the manifest, the archive and any deltas.
func updateFiles(dir string, c config, target string) ([]string, error) {
	manifest := "update-" + target + ".json"
	if _, err := os.Stat(filepath.Join(dir, manifest)); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	archive := fmt.Sprintf("%s-%s-%s.tar.gz", c.Slug, c.Version, target)
	if info, err := os.Stat(filepath.Join(dir, archive)); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, fmt.Errorf("update manifest without its archive: %s", filepath.Join(dir, archive))
	}
	names := []string{manifest, archive}
	deltas, err := filepath.Glob(filepath.Join(dir, "*.delta"))
	if err != nil {
		return nil, err
	}
	for _, d := range deltas {
		names = append(names, filepath.Base(d))
	}
	return names, nil
}

func portableZIP(source, target string, excluded []string) (err error) {
	f, err := os.Create(target)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	}()
	archive := zip.NewWriter(f)
	err = filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || slices.Contains(excluded, entry.Name()) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("not a regular resource: %s", path)
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		dest, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(dest, in)
		return err
	})
	closeErr := archive.Close()
	if err != nil {
		return err
	}
	return closeErr
}

// appVersionSymbol is internal/app.Version, which the linker sets from the
// version of the build, so that a release tag is the only place a version is
// written.
const appVersionSymbol = "github.com/Ciao1019/ArcMD/internal/app.Version"

// buildArgs splits the arguments of build: the platform, then the optional
// -version <tag> that a release's tag gives.
func buildArgs(args []string) (target, tag string, err error) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return "", "", fmt.Errorf("expected build <platform> [-version <tag>]")
	}
	target, args = args[0], args[1:]
	for len(args) > 0 {
		arg := args[0]
		var value string
		consumed := 1
		switch {
		case arg == "-version" || arg == "--version":
			if len(args) < 2 {
				return "", "", fmt.Errorf("%s needs a tag, as -version v2.0.0", arg)
			}
			value, consumed = args[1], 2
		case strings.HasPrefix(arg, "-version="):
			value = strings.TrimPrefix(arg, "-version=")
		case strings.HasPrefix(arg, "--version="):
			value = strings.TrimPrefix(arg, "--version=")
		default:
			return "", "", fmt.Errorf("unexpected argument %q", arg)
		}
		if tag != "" {
			return "", "", fmt.Errorf("-version given more than once")
		}
		if strings.TrimSpace(value) == "" {
			return "", "", fmt.Errorf("%s needs a tag, as -version v2.0.0", arg)
		}
		tag, args = value, args[consumed:]
	}
	return target, tag, nil
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println("Usage: go run ./tools/ci version | build <darwin/arm64|darwin/amd64|windows/amd64|linux/amd64|linux/arm64> [-version <tag>]")
		fmt.Println("A release's tag gives the version: -version v2.0.0 builds ArcMD 2.0.0,")
		fmt.Println("named so in place of mygo.json's version, in the packages and in the app.")
		return nil
	}
	command := args[0]
	if command != "version" && command != "build" {
		return fmt.Errorf("expected version or build <platform>")
	}
	root, err := toolutil.Root()
	if err != nil {
		return err
	}
	c, err := metadata(root)
	if err != nil {
		return err
	}
	if command == "version" {
		if len(args) > 1 {
			return fmt.Errorf("version takes no arguments")
		}
		fmt.Println(c.Version)
		return nil
	}
	target, tag, err := buildArgs(args[1:])
	if err != nil {
		return err
	}
	if tag != "" {
		version, err := releaseVersion(tag)
		if err != nil {
			return err
		}
		c.Version = version
	}
	if !slices.Contains([]string{"darwin/amd64", "darwin/arm64", "windows/amd64", "windows/386", "linux/amd64", "linux/arm64"}, target) {
		return fmt.Errorf("unsupported platform %q", target)
	}
	goos, arch, _ := strings.Cut(target, "/")
	env := toolutil.Env(os.Environ(), map[string]string{"GOOS": goos, "GOARCH": arch, "CGO_ENABLED": "0"})
	raw, err := toolutil.Output(root, env, "go", "list", "-json", mygo)
	if err != nil {
		return err
	}
	var pkg struct{ Imports []string }
	if err := json.Unmarshal([]byte(raw), &pkg); err != nil {
		return err
	}
	if err := checkBackend(pkg.Imports, target); err != nil {
		return err
	}
	mygoVersion, err := toolutil.Output(root, nil, "go", "list", "-m", "-f", "{{.Version}}", mygo)
	if err != nil {
		return err
	}
	if mygoVersion == "" {
		return fmt.Errorf("go.mod must pin a released MyGo version")
	}
	// mygo build names the packages, the installer and the update manifest with
	// this version; the -X after its own flags then puts the same version into
	// the app, which plugins' engines, MCP and the updater read.
	ldflags := "-X " + appVersionSymbol + "=" + c.Version
	if extra := strings.TrimSpace(os.Getenv("MYGO_LDFLAGS")); extra != "" {
		ldflags = extra + " " + ldflags
	}
	env = toolutil.Env(os.Environ(), map[string]string{"GOOS": "", "GOARCH": "", "CGO_ENABLED": "0", "MYGO_LDFLAGS": ldflags})
	if err := toolutil.Run(context.Background(), root, env, os.Stdout, "go", "run", mygo+"/cmd/mygo@"+mygoVersion, "build", "-platform", target, "-version", c.Version, "-o", "dist"); err != nil {
		return err
	}
	names, err := collect(root, c, target)
	if err != nil {
		return err
	}
	for _, name := range names {
		fmt.Println(filepath.Join(root, "dist/release", name))
	}
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Packaging failed:", err)
		os.Exit(1)
	}
}
