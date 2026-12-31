package fontlib

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

func fontFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestImportDeduplicatesAndRestoresFonts(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "fonts")}
	source := fontFile(t, "我的字体.ttf", goregular.TTF)
	registered := false
	asset, added, err := s.Import(source, func(a Asset) error {
		registered = bytes.Equal(a.Data, goregular.TTF) && len(a.Faces) == 1 && a.Faces[0].Family == "Go"
		return nil
	})
	if err != nil || !added || !registered {
		t.Fatalf("import: added=%v registered=%v err=%v", added, registered, err)
	}
	other := fontFile(t, "renamed.TTF", goregular.TTF)
	duplicate, added, err := s.Import(other, nil)
	if err != nil || added || duplicate.ID != asset.ID {
		t.Fatalf("duplicate: %v %v %+v", added, err, duplicate)
	}
	assets, err := s.Load()
	if err != nil || len(assets) != 1 || assets[0].ID != asset.ID || !bytes.Equal(assets[0].Data, goregular.TTF) {
		t.Fatalf("restored: %v %+v", err, assets)
	}
	if err := s.Remove(asset.ID); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(source); err != nil || !bytes.Equal(data, goregular.TTF) {
		t.Fatalf("original changed: %v", err)
	}
	if assets, err := s.Load(); err != nil || len(assets) != 0 {
		t.Fatalf("removed font restored: %v %+v", err, assets)
	}
}

func TestFontMetadataAndInvalidImports(t *testing.T) {
	a, err := Inspect(gomono.TTF)
	if err != nil || len(a.Faces) != 1 || a.Faces[0].Family != "Go Mono" || !a.Faces[0].Monospaced {
		t.Fatalf("monospaced font: %v %+v", err, a)
	}
	s := Store{Dir: filepath.Join(t.TempDir(), "fonts")}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"broken.ttf", []byte("not a font")},
		{"empty.otf", nil},
		{"archive.zip", goregular.TTF},
	} {
		if _, _, err := s.Import(fontFile(t, tc.name, tc.data), nil); err == nil {
			t.Errorf("accepted %s", tc.name)
		}
	}
	if err := s.Remove("../original.ttf"); err == nil {
		t.Fatal("accepted an external removal path")
	}
	assets, err := s.Load()
	if err != nil || len(assets) != 0 {
		t.Fatalf("invalid imports left files: %v %+v", err, assets)
	}
}

func TestRegistrationFailureDoesNotPersistFont(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "fonts")}
	want := errors.New("registration failed")
	_, _, err := s.Import(fontFile(t, "regular.ttf", goregular.TTF), func(Asset) error { return want })
	if !errors.Is(err, want) {
		t.Fatalf("registration error: %v", err)
	}
	if assets, err := s.Load(); err != nil || len(assets) != 0 {
		t.Fatalf("failed font persisted: %v %+v", err, assets)
	}
}

func TestOversizedFontIsRejectedBeforeReading(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "fonts")}
	file := fontFile(t, "large.ttf", nil)
	if err := os.Truncate(file, MaxFontBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Import(file, nil); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized font: %v", err)
	}
}

func TestFontCollectionKeepsEachFamilyAndFaceIndex(t *testing.T) {
	fonts := [][]byte{goregular.TTF, gomono.TTF}
	header := 12 + 4*len(fonts)
	data := make([]byte, header)
	copy(data, "ttcf")
	binary.BigEndian.PutUint32(data[4:], 0x00010000)
	binary.BigEndian.PutUint32(data[8:], uint32(len(fonts)))
	for i, original := range fonts {
		for len(data)%4 != 0 {
			data = append(data, 0)
		}
		start := len(data)
		binary.BigEndian.PutUint32(data[12+4*i:], uint32(start))
		face := bytes.Clone(original)
		for table := 0; table < int(binary.BigEndian.Uint16(face[4:])); table++ {
			offset := 12 + table*16 + 8
			binary.BigEndian.PutUint32(face[offset:], binary.BigEndian.Uint32(face[offset:])+uint32(start))
		}
		data = append(data, face...)
	}
	asset, err := Inspect(data)
	if err != nil || asset.Ext != ".ttc" || len(asset.Faces) != 2 || asset.Faces[0].Family != "Go" || asset.Faces[1].Family != "Go Mono" || asset.Faces[1].Index != 1 {
		t.Fatalf("collection metadata: %+v %v", asset, err)
	}
	s := Store{Dir: filepath.Join(t.TempDir(), "fonts")}
	if _, added, err := s.Import(fontFile(t, "collection.TTC", data), nil); err != nil || !added {
		t.Fatalf("collection import: added=%v %v", added, err)
	}
	loaded, err := s.Load()
	if err != nil || len(loaded) != 1 || len(loaded[0].Faces) != 2 {
		t.Fatalf("collection restore: %+v %v", loaded, err)
	}
}

// Reuse the Mac Roman license record in a private copy of Go Regular so
// the legacy subfamily stays Regular even when the typographic name differs.
func withTypographicStyle(t *testing.T, style string) []byte {
	t.Helper()
	data := bytes.Clone(goregular.TTF)
	be := binary.BigEndian
	for i := range int(be.Uint16(data[4:])) {
		table := data[12+16*i:]
		if string(table[:4]) != "name" {
			continue
		}
		names := data[be.Uint32(table[8:]):]
		storage := names[be.Uint16(names[4:]):]
		for j := range int(be.Uint16(names[2:])) {
			record := names[6+12*j:]
			if be.Uint16(record) == 1 && be.Uint16(record[6:]) == 13 && len(style) <= int(be.Uint16(record[8:])) {
				be.PutUint16(record[6:], 17)
				be.PutUint16(record[8:], uint16(len(style)))
				copy(storage[be.Uint16(record[10:]):], style)
				return data
			}
		}
	}
	t.Fatal("no suitable name record in Go Regular")
	return nil
}

func TestImportAndReloadFamilyStyles(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	want := map[string]string{}
	for style, data := range map[string][]byte{"Regular": goregular.TTF, "Medium": withTypographicStyle(t, " Medium ")} {
		asset, added, err := store.Import(fontFile(t, "font.ttf", data), nil)
		if err != nil || !added {
			t.Fatalf("import %s: added=%v err=%v", style, added, err)
		}
		if face := asset.Faces[0]; face.Family != "Go" || face.Style != style {
			t.Errorf("imported Go %s as %+v", style, face)
		}
		want[asset.ID] = style
	}
	assets, err := store.Load()
	if err != nil || len(assets) != 2 {
		t.Fatalf("loaded %d fonts: %v", len(assets), err)
	}
	for _, asset := range assets {
		if face := asset.Faces[0]; face.Family != "Go" || face.Style != want[asset.ID] {
			t.Errorf("restored Go %s as %+v", want[asset.ID], face)
		}
	}
}

func TestUnusableTypographicStyleFallsBackToSubfamily(t *testing.T) {
	for _, style := range []string{"", "   ", "Me\x00dium", strings.Repeat("a", 129)} {
		asset, err := Inspect(withTypographicStyle(t, style))
		if err != nil || asset.Faces[0].Style != "Regular" {
			t.Errorf("typographic style %q: faces=%+v err=%v", style, asset.Faces, err)
		}
	}
}

func TestSystemDirsReadsFontconfigAndXDG(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fontconfig folders are only read on Linux")
	}
	root := t.TempDir()
	listed := filepath.Join(root, "listed")
	shared := filepath.Join(root, "share", "fonts")
	for _, dir := range []string{listed, shared} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	conf := filepath.Join(root, "fonts.conf")
	xml := "<?xml version=\"1.0\"?><fontconfig><dir>" + listed + "</dir></fontconfig>"
	if err := os.WriteFile(conf, []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FONTCONFIG_FILE", conf)
	t.Setenv("XDG_DATA_DIRS", filepath.Join(root, "share"))
	dirs := SystemDirs()
	for _, want := range []string{listed, shared} {
		if !slices.Contains(dirs, want) {
			t.Errorf("%s is missing from %v", want, dirs)
		}
	}
}
