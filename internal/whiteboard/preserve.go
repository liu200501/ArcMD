package whiteboard

import (
	"bytes"
	"encoding/json"
)

// The canvas does not edit the file table. Keep one immutable copy across
// undo snapshots, and avoid re-encoding large data URLs on every dirty check.
type sceneFiles struct {
	data   json.RawMessage
	digest [32]byte
}

// ArcMD uses a rectangle on the canvas for an unsupported element. Keep the
// original fields and the initial rectangle separately so its defaults never
// replace the image type, transparent colors, precise coordinates, etc.
// These snapshots are immutable and shared by clones and undo history.
type importedElement struct {
	original json.RawMessage
	initial  json.RawMessage
	label    *importedLabel
}

func (el *Element) preserveImported(data json.RawMessage) error {
	initial, err := json.Marshal(toRawElement(el))
	if err != nil {
		return err
	}
	el.imported = &importedElement{original: data, initial: initial}
	return nil
}

// Apply only actual edits, including fields cleared to their omitted value.
// RawMessage keeps unrecognized fields and large integer IDs lossless.
func (el *Element) sceneElement() (any, error) {
	re := toRawElement(el)
	orig := el.imported
	if orig == nil {
		return re, nil
	}
	data, err := json.Marshal(re)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(data, orig.initial) {
		return orig.original, nil
	}
	var saved, initial, now map[string]json.RawMessage
	if err := json.Unmarshal(orig.original, &saved); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(orig.initial, &initial); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &now); err != nil {
		return nil, err
	}
	for k, v := range now {
		if !bytes.Equal(initial[k], v) {
			saved[k] = v
		}
	}
	for k := range initial {
		if _, ok := now[k]; !ok {
			delete(saved, k)
		}
	}
	return saved, nil
}

// Excalidraw extensions may put arbitrarily nested values in customData.
// The placeholder only needs the common fields of an unsupported type.
func readSceneElement(data json.RawMessage) (rawElement, error) {
	var entry struct {
		rawElement
		CustomData json.RawMessage `json:"customData"`
	}
	if err := json.Unmarshal(data, &entry); err != nil {
		return rawElement{}, err
	}
	re := entry.rawElement
	if len(entry.CustomData) != 0 {
		if err := json.Unmarshal(entry.CustomData, &re.CustomData); err != nil {
			if isValidKind(ElementKind(re.Type)) {
				return rawElement{}, err
			}
			re.CustomData = nil
		}
	}
	return re, nil
}
