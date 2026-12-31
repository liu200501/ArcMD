package whiteboard

import (
	"encoding/json"
	"errors"
	"slices"
)

// The editor folds a bound text into its host. An imported host still needs
// both records on disk. The snapshot is shared by history and duplicates.
type importedLabel struct {
	before Element
	text   rawElement
	data   json.RawMessage
}

func (l *importedLabel) encode(s *Scene, current *Element) (any, any, error) {
	host := *current
	old, text := &l.before, &l.text
	host.Text, host.FontSize, host.FontFamily, host.TextAlign = old.Text, old.FontSize, old.FontFamily, old.TextAlign
	saved, err := host.sceneElement()
	if err != nil {
		return nil, nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(l.data, &raw); err != nil {
		return nil, nil, err
	}
	label := make(map[string]any, len(raw))
	for key, val := range raw {
		label[key] = val
	}
	if current.Text != text.Text {
		label["text"] = current.Text
		if _, ok := label["originalText"]; ok {
			label["originalText"] = current.Text
		}
	}
	folded := *old
	folded.foldText(*text)
	if current.TextAlign != folded.TextAlign {
		label["textAlign"] = current.TextAlign
	}
	if current.FontFamily != folded.FontFamily {
		label["fontFamily"] = current.FontFamily
		if raw := text.FontFamily; len(raw) > 0 && raw[0] >= '0' && raw[0] <= '9' {
			if n, ok := map[string]int{"hand": 1, "sans": 2, "mono": 3}[current.FontFamily]; ok {
				label["fontFamily"] = n
			}
		}
	}
	if current.FontSize != folded.FontSize {
		label["fontSize"] = current.FontSize
	}
	if current.FrameID != old.FrameID {
		label["frameId"] = current.FrameID
	}
	if !slices.Equal(current.GroupIDs, old.GroupIDs) {
		label["groupIds"] = current.GroupIDs
	}
	if dx := host.X - old.X + (host.W-old.W)/2; dx != 0 {
		label["x"] = text.X + dx
	}
	if dy := host.Y - old.Y + (host.H-old.H)/2; dy != 0 {
		label["y"] = text.Y + dy
	}
	if da := host.Angle - old.Angle; da != 0 {
		label["angle"] = text.Angle + da
	}
	if host.ID != old.ID {
		// IDs must remain deterministic across repeated digest calls.
		id := host.ID + "-label"
		for slices.ContainsFunc(s.Elements, func(el *Element) bool {
			return el != nil && (el.ID == id || el.imported != nil && el.imported.label != nil && el.imported.label.text.ID == id)
		}) {
			id += "_"
		}
		label["id"], label["containerId"] = id, host.ID
		fields, ok := saved.(map[string]json.RawMessage)
		if !ok {
			return nil, nil, errors.New("whiteboard: copied label has no imported host")
		}
		if refs := fields["boundElements"]; len(refs) > 0 && string(refs) != "null" {
			var links []map[string]json.RawMessage
			if err := json.Unmarshal(refs, &links); err != nil {
				return nil, nil, err
			}
			for _, link := range links {
				var target string
				if json.Unmarshal(link["id"], &target) == nil && target == text.ID {
					link["id"], _ = json.Marshal(id)
				}
			}
			fields["boundElements"], err = json.Marshal(links)
		}
	}
	return saved, label, err
}
