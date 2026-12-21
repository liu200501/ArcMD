package dbview

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestTableIMEDismissesNativeCandidateOnForcedCancel verifies the P2 macOS E2E
// finding: abandoning an active IME composition via blur or cell change must
// invoke dismissTableNativeIME so macOS SCIM tears down its floating candidate
// panel immediately, while normal commit/cancel paths do not trigger it.
func TestTableIMEDismissesNativeCandidateOnForcedCancel(t *testing.T) {
	orig := dismissTableNativeIME
	dismisses := 0
	dismissTableNativeIME = func() { dismisses++ }
	t.Cleanup(func() { dismissTableNativeIME = orig })

	st := NewState(nil)
	cl := &tableIMEClient{st: st}

	// 1. Normal IME commit clears marked before clearTableIME: must not call dismiss.
	st.tableIME.recordID = "r1"
	st.tableIME.propID = "p1"
	st.tableIME.marked = "ni"
	cl.ReplaceText(nil, "你")
	st.clearTableIME()
	if dismisses != 0 {
		t.Fatalf("normal IME commit must not force-dismiss native IME, got %d", dismisses)
	}

	// 2. Normal IME self-cancel (SetMarkedText("")) clears marked before clearTableIME.
	st.tableIME.recordID = "r1"
	st.tableIME.propID = "p1"
	st.tableIME.marked = "ni"
	cl.SetMarkedText(nil, "", ui.TextInputRange{})
	if dismisses != 0 {
		t.Fatalf("IME self-cancel must not force-dismiss native IME, got %d", dismisses)
	}

	// 3. Focus blur while marked text is still active must force-dismiss native IME.
	st.tableIME.recordID = "r1"
	st.tableIME.propID = "p1"
	st.tableIME.marked = "ab"
	st.commitTableIMEOnBlur(Options{})
	if dismisses != 1 {
		t.Fatalf("expected blur during active preedit to call dismissTableNativeIME once, got %d", dismisses)
	}
	if st.tableIME.hasSession() {
		t.Fatalf("expected tableIME cleared after blur")
	}

	// 4. Moving focus to another cell while marked text is active must also dismiss.
	st.FocusRow, st.FocusCol, st.FocusRecordID = 0, 1, "r1"
	st.tableIME.recordID = "r1"
	st.tableIME.propID = "p1"
	st.tableIME.marked = "cd"
	st.SetTableFocusRecord(1, 1, "r2")
	if dismisses != 2 {
		t.Fatalf("expected switching cell during active preedit to call dismissTableNativeIME, got %d", dismisses)
	}
}
