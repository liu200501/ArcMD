package whiteboard

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const sceneWithImage = `{
  "type":"excalidraw","version":2,"source":"https://excalidraw.com",
  "elements":[
    {"id":"pic","type":"image","x":0,"y":10.123456789,"width":300,"height":200,
     "strokeColor":"transparent","backgroundColor":"transparent","fillStyle":"solid",
     "strokeWidth":2,"strokeStyle":"solid","roughness":1,"opacity":100,"seed":7,
     "version":3,"isDeleted":false,"status":"saved","fileId":"f00d","scale":[-1,1],
     "customData":{"nested":{"v":true}},"crop":{"x":5,"y":7},"versionNonce":123,"link":null},
    {"id":"future","type":"widget","seed":42,"x":1,"y":2,"width":3,"height":4,
     "payload":{"id":9007199254740993,"values":[null,2,"other"]}}
  ],
  "files":{"f00d":{"mimeType":"image/png","id":"f00d","dataURL":"data:image/png;base64,iVBORw0KGgo=","created":1}}
}`

// Read the saved JSON independently. Reopening it in ArcMD alone would mask
// losses if the reader and writer both discarded the same fields.
func checkPreservedScene(t *testing.T, raw string, moved bool, count int) {
	t.Helper()
	read := func(s string) ([]map[string]any, map[string]any) {
		var data struct {
			Elements []map[string]any
			Files    map[string]any
		}
		dec := json.NewDecoder(strings.NewReader(s))
		dec.UseNumber()
		if err := dec.Decode(&data); err != nil {
			t.Fatal(err)
		}
		return data.Elements, data.Files
	}
	old, files := read(sceneWithImage)
	got, gotFiles := read(raw)
	if len(got) != count {
		t.Fatalf("saved %d elements, want %d", len(got), count)
	}
	if moved {
		old[0]["x"] = json.Number("52")
		old[0]["version"] = json.Number("4")
	}
	if !reflect.DeepEqual(old, got[:2]) {
		t.Errorf("changed imported elements: %v", got[:2])
	}
	if !reflect.DeepEqual(files, gotFiles) {
		t.Errorf("files = %v, want %v", gotFiles, files)
	}
}

func TestPreserveImportedElementsAndFiles(t *testing.T) {
	s, err := Decode(sceneWithImage)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHistory()
	h.Begin(s)
	s.Elements = append(s.Elements, NewElement(KindRectangle, 400, 40, 2, 3))
	if !h.Commit(s) {
		t.Fatal("lost edit")
	}
	check := func(scene *Scene, count int) {
		t.Helper()
		raw, err := scene.Encode()
		if err != nil {
			t.Fatal(err)
		}
		checkPreservedScene(t, raw, false, count)
	}
	check(s, 3)
	prev, ok := h.Undo(s)
	if !ok {
		t.Fatal("missing undo")
	}
	check(prev, 2)
	next, ok := h.Redo(prev)
	if !ok {
		t.Fatal("missing redo")
	}
	check(next, 3)

	clone := s.Clone()
	clone.Elements[0].X = 52
	clone.Elements[0].Version++
	svg, err := ExportEmbeddedSVG(clone, DefaultLightPalette())
	if err != nil {
		t.Fatal(err)
	}
	payload, err := extractSVGPayload(svg)
	if err != nil {
		t.Fatal(err)
	}
	checkPreservedScene(t, payload, true, 3)
	check(s, 3)
	reopened, err := Decode(svg)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Digest() != clone.Digest() {
		t.Fatal("digest changed when reopening an embedded scene")
	}
}

func TestPreservedFilesContributeToDigest(t *testing.T) {
	a, err := Decode(sceneWithImage)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Decode(strings.Replace(sceneWithImage, "iVBORw0KGgo=", "YWJj", 1))
	if err != nil {
		t.Fatal(err)
	}
	if a.Digest() == b.Digest() {
		t.Fatal("image replacement did not change the scene digest")
	}
}

// The editor folds a label into its container. Other readers still need
// both sides of that reference, including on a duplicate of the image.
func TestPreserveImportedImageLabel(t *testing.T) {
	const input = `{"type":"excalidraw","version":2,"elements":[
	  {"type":"image","id":"pic","fileId":"file","x":2,"y":3,"width":40,"height":35,
	   "boundElements":[{"id":"caption","type":"text","extra":9007199254740993}]},
	  {"type":"text","id":"caption","containerId":"pic","text":"Label","originalText":"Label",
	   "x":3,"y":2,"width":36,"height":18,"fontFamily":2,"custom":9007199254740993}],
	  "files":{"file":{"dataURL":"data:image/png;base64,AQID"},"other":{"id":"other"}}}`
	s, err := Decode(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Elements) != 1 || s.Elements[0].Text != "Label" {
		t.Fatal("expected the label folded into the image")
	}
	dup := s.Elements[0].Clone()
	dup.ID, dup.Text, dup.X = "copy", "Changed", 42
	s.Elements = append(s.Elements, dup)
	raw, err := s.Encode()
	if err != nil {
		t.Fatal(err)
	}
	type record struct {
		ID, Type, FileID, ContainerID, Text, OriginalText string
		X                                                 float32
		Custom                                            json.Number
		BoundElements                                     []struct {
			ID    string
			Extra json.Number
		}
	}
	var out struct {
		Elements []record
		Files    map[string]json.RawMessage
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Elements) != 4 || len(out.Files) != 2 {
		t.Fatal(raw)
	}
	for i, want := range []string{"Label", "Changed"} {
		host, label := out.Elements[2*i], out.Elements[2*i+1]
		if host.Type != "image" || host.FileID != "file" || host.Text != "" ||
			len(host.BoundElements) != 1 || host.BoundElements[0].ID != label.ID ||
			host.BoundElements[0].Extra != "9007199254740993" || label.Custom != "9007199254740993" ||
			label.Type != "text" || label.ContainerID != host.ID || label.X != host.X+1 ||
			label.Text != want || label.OriginalText != want {
			t.Fatal(raw)
		}
	}
	if out.Elements[1].ID != "caption" || out.Elements[3].ID == "caption" || out.Elements[3].ID == "" {
		t.Fatal("the duplicate and original must have distinct label IDs")
	}
	got, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Digest() != s.Digest() {
		t.Fatal("label changed on reopen")
	}
}

func TestPreserveImportedElementClearsOptionalFields(t *testing.T) {
	s, err := Decode(`{"elements":[{"type":"image","id":"pic","fileId":"f","angle":1,"link":"a","groupIds":["one"]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	el := s.Elements[0]
	el.Angle, el.Link, el.GroupIDs = 0, "", nil
	raw, err := s.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, `"angle"`) || strings.Contains(raw, `"groupIds"`) ||
		strings.Contains(raw, `"link"`) || !strings.Contains(raw, `"fileId": "f"`) {
		t.Fatalf("cleared fields came back: %s", raw)
	}
}
