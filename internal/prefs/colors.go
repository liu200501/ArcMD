package prefs

import "encoding/json"

type ColorPresets map[int]ColorPreset

type ColorPreset struct {
	Color      *string `json:"color,omitempty"`     // Nil keeps the text color. An empty string resets it.
	Background *string `json:"highlight,omitempty"` // Nil keeps the background. An empty string clears it.
}

// UnmarshalJSON skips invalid slots and keeps the remaining presets.
func (p *ColorPresets) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	*p = nil
	if json.Unmarshal(data, &raw) != nil {
		return nil
	}
	for i, key := range []string{"1", "2", "3", "4"} {
		var item ColorPreset
		if v, ok := raw[key]; !ok || json.Unmarshal(v, &item) != nil || item.Color == nil && item.Background == nil {
			continue
		}
		if *p == nil {
			*p = make(ColorPresets)
		}
		(*p)[i+1] = item
	}
	return nil
}
