package space

import (
	"maps"
	"slices"
)

// FolderStyle stores optional per-folder sidebar appearance overrides: a
// preset color name for its expanded card and glyph, and either an emoji
// Icon or a Lucide Symbol name (never both).
type FolderStyle struct {
	Color  string `json:"color,omitempty"`
	Icon   string `json:"icon,omitempty"`
	Symbol string `json:"symbol,omitempty"`
}

// Empty reports whether no visual override is set.
func (fs FolderStyle) Empty() bool {
	return fs.Color == "" && fs.Icon == "" && fs.Symbol == ""
}

// FolderColors lists the supported folder color preset names in palette order.
// The empty string means the default neutral expanded card.
var FolderColors = []string{"", "green", "blue", "purple", "amber", "pink", "red", "orange"}

// IsValidFolderColor reports whether color is a recognized preset name.
func IsValidFolderColor(color string) bool {
	return slices.Contains(FolderColors, color)
}

func normalizeFolderStyle(fs FolderStyle) FolderStyle {
	if !IsValidFolderColor(fs.Color) {
		fs.Color = ""
	}
	if fs.Symbol != "" {
		fs.Icon = ""
	}
	return fs
}

// FolderStyleOf returns the style override stored for the folder at rel, or
// the zero value if none is configured.
func (s *Space) FolderStyleOf(rel string) FolderStyle {
	if s == nil {
		return FolderStyle{}
	}
	return s.FolderStyles[rel]
}

// SetFolderColor sets or clears the preset color for the folder at rel.
// Invalid color names normalize to "".
func (s *Space) SetFolderColor(rel, color string) {
	if s == nil || rel == "" {
		return
	}
	if !IsValidFolderColor(color) {
		color = ""
	}
	fs := s.FolderStyles[rel]
	fs.Color = color
	s.putFolderStyle(rel, fs)
}

// SetFolderIcon sets or clears the emoji or Lucide symbol for the folder at
// rel. When symbol is non-empty it wins over emoji.
func (s *Space) SetFolderIcon(rel, emoji, symbol string) {
	if s == nil || rel == "" {
		return
	}
	if symbol != "" {
		emoji = ""
	}
	fs := s.FolderStyles[rel]
	fs.Icon = emoji
	fs.Symbol = symbol
	s.putFolderStyle(rel, fs)
}

func (s *Space) putFolderStyle(rel string, fs FolderStyle) {
	fs = normalizeFolderStyle(fs)
	if fs.Empty() {
		delete(s.FolderStyles, rel)
		if len(s.FolderStyles) == 0 {
			s.FolderStyles = nil
		}
		return
	}
	if s.FolderStyles == nil {
		s.FolderStyles = make(map[string]FolderStyle)
	}
	s.FolderStyles[rel] = fs
}

func cloneFolderStyles(src map[string]FolderStyle) map[string]FolderStyle {
	if len(src) == 0 {
		return nil
	}
	return maps.Clone(src)
}
