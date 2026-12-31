package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPageDisplayKeyboardAndSelection(t *testing.T) {
	a, tt := newTestApp(t)
	ed := a.doc.ed
	focusDocument(a, tt)
	ed.SetSelection(1, 3)
	tt.Frame()
	selection, revision := ed.SelectedText(), ed.Revision()
	if selection == "" || !ed.Focused() {
		t.Fatal("expected a focused editor with a text selection")
	}
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Home reaches the view tiles as one stop, then Down reaches Page Display.
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	for _, back := range []ui.Key{ui.KeyLeft, ui.KeyEscape} {
		if !tt.Focused("页面显示") {
			t.Fatal("expected focus on Page Display")
		}
		tt.Key(0, ui.KeyRight)
		tt.Frame()
		if !tt.Focused("窄") || !tt.HasText("更多外观设置…") {
			t.Fatal("Right did not focus the first width in Page Display")
		}
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		if !tt.Focused("标准") {
			t.Fatal("Down did not advance to the second width")
		}
		tt.Key(0, back)
		tt.Frame()
		if !a.moreMenuOpen || tt.HasText("更多外观设置…") || !tt.Focused("页面显示") {
			t.Fatalf("%v did not return to the parent menu", back)
		}
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.moreMenuOpen || !ed.Focused() || ed.Anchor != 1 || ed.Caret != 3 || ed.SelectedText() != selection || ed.Revision() != revision {
		t.Fatalf("after Escape: menu=%v focus=%v selection=%d:%d text=%q revision=%d", a.moreMenuOpen, ed.Focused(), ed.Anchor, ed.Caret, ed.SelectedText(), ed.Revision())
	}
}

func TestPageDisplayHoverAndTouch(t *testing.T) {
	t.Run("cross into submenu", func(t *testing.T) {
		_, tt := newTestApp(t)
		settle(tt)
		if err := tt.Click("更多"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		parent, ok := tt.Find("页面显示")
		if !ok {
			t.Fatal("missing Page Display")
		}
		from := parent.Center()
		tt.MoveTo(from)
		settle(tt)
		child, ok := tt.Find("较宽")
		if !ok {
			t.Fatal("hover did not open Page Display")
		}
		to := child.Center()
		for i := 1; i <= 8; i++ {
			f := float32(i) / 8
			tt.MoveTo(ui.Point{X: from.X + (to.X-from.X)*f, Y: from.Y + (to.Y-from.Y)*f})
			tt.Frame()
		}
		settle(tt)
		if !tt.Focused("较宽") || !tt.HasText("更多外观设置…") {
			t.Fatal("pointer could not cross into Page Display")
		}
	})

	t.Run("tap without hover", func(t *testing.T) {
		a, tt := newTestApp(t)
		settle(tt)
		tap := func(name string) {
			t.Helper()
			r, ok := tt.Find(name)
			if !ok {
				t.Fatalf("missing tap target %q", name)
			}
			p := r.Center()
			// Touch reports the raw contact. The platform also delivers its
			// primary pointer stream, which drives native menu activation.
			tt.Touch(1, ui.TouchBegan, p)
			tt.FingerDown(p)
			tt.Touch(1, ui.TouchEnded, p)
			tt.FingerUp(p)
			settle(tt)
		}
		tap("更多")
		tap("页面显示")
		tap("较宽")
		if a.prefs.Page != "wide" || !tt.HasText("更多外观设置…") {
			t.Fatalf("touch did not apply width and keep Page Display open: %q", a.prefs.Page)
		}
	})
}
