package editor

import "github.com/egoist/mygo/ui"

// LinkHover describes the link or local path under the pointer: what it
// points to and where the pointer was, in window coordinates. URL is empty
// when the pointer left every link.
type LinkHover struct {
	URL     string
	Pointer ui.Point
}
