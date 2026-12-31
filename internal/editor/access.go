package editor

const (
	// Keep full accessibility text for ordinary documents, and bound huge
	// documents to a quantized window around the selection so frame-end AX
	// serialization never flattens or copies megabytes on every keystroke.
	accessWindowThreshold = 16_384
	accessWindowHalf      = 1024
	accessWindowStep      = 512
)

func (e *Editor) accessText() string {
	n := e.Len()
	if n <= accessWindowThreshold {
		return e.displayText()
	}
	sel := e.Selection().Range
	lo := max(0, (sel.Start-accessWindowHalf)/accessWindowStep*accessWindowStep)
	hi := min(n, ((max(sel.End, sel.Start)+accessWindowHalf+accessWindowStep-1)/accessWindowStep)*accessWindowStep)
	if hi-lo > 4*accessWindowHalf {
		hi = min(n, lo+4*accessWindowHalf)
	}
	rev := e.Revision()
	if e.accessDoc == e.Doc && e.accessRev == rev && e.accessStart == lo && e.accessEnd == hi {
		return e.accessVal
	}
	e.accessVal = e.Engine.TextRange(lo, hi)
	e.accessDoc, e.accessRev, e.accessStart, e.accessEnd = e.Doc, rev, lo, hi
	return e.accessVal
}
