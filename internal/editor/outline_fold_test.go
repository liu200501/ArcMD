package editor

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func outlineFoldDoc() *Editor {
	var md strings.Builder
	section := func(heading string) {
		md.WriteString(heading + "\n\n")
		for range 30 {
			md.WriteString("text\n\n")
		}
	}
	md.WriteString("# Title\n\n")
	section("## Alpha")
	section("### Alpha child")
	section("#### Alpha grandchild")
	section("## Beta")
	section("### Beta child")
	section("#### Beta grandchild")
	section("## Gamma")
	return New(md.String())
}

func outlineFoldTester(e *Editor) *ui.Tester {
	open := true
	return ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{Width: w, Theme: c.Theme(), Outline: open, SetOutline: func(o bool) { open = o }})
	}, 1400, 650)
}

func TestOutlineFoldToggleHidesSubheadings(t *testing.T) {
	e := outlineFoldDoc()
	tt := outlineFoldTester(e)
	tt.Frame()

	for _, text := range []string{"Alpha child", "Alpha grandchild", "Beta child", "Beta grandchild", "Gamma"} {
		if !tt.HasText(text) {
			t.Fatalf("outline missing %q", text)
		}
	}
	// Only headings with subheadings carry a toggle: Gamma is the last
	// heading and has none under it.
	if _, ok := tt.Find("折叠子标题：Gamma"); ok {
		t.Fatal("leaf heading Gamma should have no fold toggle")
	}
	alphaText, ok := tt.Find("Alpha")
	if !ok {
		t.Fatal("missing Alpha text")
	}
	gammaText, ok := tt.Find("Gamma")
	if !ok {
		t.Fatal("missing Gamma text")
	}
	if alphaText.X != gammaText.X {
		t.Fatalf("same-level texts should line up: Alpha X=%v Gamma X=%v", alphaText.X, gammaText.X)
	}

	// Folding Beta hides its whole subtree; Alpha's stays.
	if err := tt.Click("折叠子标题：Beta"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Beta child") || tt.HasText("Beta grandchild") {
		t.Fatal("folded Beta still shows its subheadings")
	}
	if !tt.HasText("Alpha child") || !tt.HasText("Gamma") {
		t.Fatal("folding Beta hid headings outside Beta")
	}
	tt.Advance(outlineFoldSlide)
	tt.Frame()
	betaRow, ok := tt.Find("跳到 Beta")
	if !ok {
		t.Fatal("folded Beta row gone")
	}
	gammaRow, ok := tt.Find("跳到 Gamma")
	if !ok {
		t.Fatal("missing Gamma row")
	}
	if want := betaRow.Y + betaRow.H; gammaRow.Y != want {
		t.Fatalf("Gamma should follow folded Beta directly: Beta bottom=%v Gamma Y=%v", want, gammaRow.Y)
	}

	// Reopening Beta and folding Beta child hides only the grandchild.
	if err := tt.Click("展开子标题：Beta"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Beta grandchild") {
		t.Fatal("expanding Beta did not restore its subheadings")
	}
	// The restored rows sit directly under Beta again.
	tt.Advance(outlineFoldSlide)
	tt.Frame()
	childRow, ok := tt.Find("跳到 Beta child")
	if !ok {
		t.Fatal("missing Beta child row after unfold")
	}
	grandchildRow, ok := tt.Find("跳到 Beta grandchild")
	if !ok {
		t.Fatal("missing Beta grandchild row after unfold")
	}
	if want := childRow.Y + childRow.H; grandchildRow.Y != want {
		t.Fatalf("Beta grandchild should follow Beta child directly: child bottom=%v grandchild Y=%v", want, grandchildRow.Y)
	}
	if err := tt.Click("折叠子标题：Beta child"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Beta grandchild") {
		t.Fatal("folded Beta child still shows its subheading")
	}
	if !tt.HasText("Beta child") {
		t.Fatal("folded Beta child row gone")
	}
}

// A long outline is virtualized over its shown rows: folding takes the
// hidden rows out of the scroll height, and the end stays reachable.
func TestOutlineFoldLongVirtualized(t *testing.T) {
	var md strings.Builder
	md.WriteString("# Title\n\n## Alpha\n\n")
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&md, "### A%d\n\ntext\n\n", i)
	}
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&md, "## S%02d\n\ntext\n\n", i)
	}
	e := New(md.String())
	tt := outlineFoldTester(e)
	tt.Frame()
	if len(e.outline) <= outlineAll {
		t.Fatalf("test doc should virtualize: %d headings", len(e.outline))
	}
	before := e.outlineState.list.MaxY()

	if err := tt.Click("折叠子标题：Alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if tt.HasText("A1") || tt.HasText("A10") {
		t.Fatal("folded Alpha still shows its subheadings in a long outline")
	}
	if after := e.outlineState.list.MaxY(); after > before-9*outlineRow {
		t.Fatalf("folding did not shrink the long outline: MaxY %v -> %v", before, after)
	}

	e.outlineState.list.SetY(math.MaxFloat32)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("S40") {
		t.Fatal("end of folded long outline unreachable")
	}

	e.outlineState.list.SetY(0)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("展开子标题：Alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("A1") || !tt.HasText("A10") {
		t.Fatal("expanding Alpha in a long outline did not restore its subheadings")
	}
}

func TestOutlineFoldedHeadingJumpsAndActiveMapsToAncestor(t *testing.T) {
	e := outlineFoldDoc()
	tt := outlineFoldTester(e)
	tt.Frame()

	var betaY, alphaY, alphaChildY float32
	for i, item := range e.outline {
		switch item.text {
		case "Alpha":
			alphaY = e.indexedOutline(i).y
		case "Alpha child":
			alphaChildY = e.indexedOutline(i).y
		case "Beta":
			betaY = e.indexedOutline(i).y
		}
	}

	// Clicking the toggle folds instead of jumping the page.
	e.Scroll.SetY(betaY)
	tt.Frame()
	if err := tt.Click("折叠子标题：Alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(jumpDuration)
	tt.Frame()
	if d := e.Scroll.Y() - betaY; d > 2 || d < -2 {
		t.Fatalf("fold toggle jumped the page: scroll=%v want near %v", e.Scroll.Y(), betaY)
	}

	// The reading position is inside collapsed Alpha now: the active row
	// is Alpha itself (Title is shown first, Alpha second).
	e.Scroll.SetY(alphaChildY)
	tt.Frame()
	if got := e.activeOutlineHeading(); got != 1 {
		t.Fatalf("active heading inside folded Alpha = %d; want Alpha at 1", got)
	}

	// A folded heading row still jumps to the heading.
	if err := tt.Click("跳到 Alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(jumpDuration)
	tt.Frame()
	tt.Frame()
	if d := e.Scroll.Y() - max(0, alphaY-24); d > 30 || d < -30 {
		t.Fatalf("clicking folded Alpha did not jump: scroll=%v alphaY=%v", e.Scroll.Y(), alphaY)
	}
}

// Each heading's row tip waits its own delay. Find returns the tip
// itself once it shows (top layer first), and the toggle button before
// that, so the rect tells whether the tip is up.
func TestOutlineRowTooltipsWaitPerHeading(t *testing.T) {
	e := outlineFoldDoc()
	tt := outlineFoldTester(e)
	tt.Frame()

	tipFor := func(label string) ui.Rect {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r
	}
	// Alpha's toggle at rest: a button one toggle wide at the row's left.
	if err := tt.Hover("折叠子标题：Alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	alphaToggle := tipFor("折叠子标题：Alpha")
	if alphaToggle.W > outlineToggle+4 {
		t.Fatalf("before the delay Alpha's tip already shows: %v", alphaToggle)
	}

	// Beta's tip shows after the full delay.
	if err := tt.Hover("折叠子标题：Beta"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	if r := tipFor("折叠子标题：Beta"); r.W <= outlineToggle+4 {
		t.Fatalf("Beta's tip never showed: %v", r)
	}

	// Moving straight to Alpha, its tip waits its own delay instead of
	// chaining off Beta's showing tip.
	if err := tt.Hover("折叠子标题：Alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	if r := tipFor("折叠子标题：Alpha"); r != alphaToggle {
		t.Fatalf("Alpha's tip chained off Beta's: got %v, toggle at %v", r, alphaToggle)
	}
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	if r := tipFor("折叠子标题：Alpha"); r.W <= outlineToggle+4 {
		t.Fatalf("Alpha's tip never showed after its own delay: %v", r)
	}
}

// The active heading's highlight (pill and bar) travels with its row
// while a fold glide runs, instead of vanishing or landing ahead of it.
func TestOutlineFoldHighlightFollowsGlide(t *testing.T) {
	e := outlineFoldDoc()
	tt := outlineFoldTester(e)
	tt.Frame()

	var gammaY float32
	for i, item := range e.outline {
		if item.text == "Gamma" {
			gammaY = e.indexedOutline(i).y
		}
	}
	e.Scroll.SetY(gammaY)
	tt.Frame()
	tt.Frame()

	row, ok := tt.Find("跳到 Gamma")
	if !ok {
		t.Fatal("missing Gamma row")
	}
	img := tt.Image()
	// Sample clear of the text: the pill fill at the row's right, the
	// accent bar at its left edge.
	pillAt := func(r ui.Rect) color.RGBA {
		return img.RGBAAt(int(r.X+r.W-12), int(r.Y+r.H/2))
	}
	barAt := func(r ui.Rect) color.RGBA {
		return img.RGBAAt(int(r.X+2), int(r.Y+r.H/2))
	}
	wantPill, wantBar := pillAt(row), barAt(row)

	if err := tt.Click("折叠子标题：Beta"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(40 * time.Millisecond)
	tt.Frame()
	img = tt.Image()
	mid, ok := tt.Find("跳到 Gamma")
	if !ok {
		t.Fatal("Gamma row gone mid-glide")
	}
	if mid.Y == row.Y {
		t.Fatal("Gamma row not gliding yet")
	}
	if got := pillAt(mid); !closeColor(got, s.RGB(wantPill.R, wantPill.G, wantPill.B), 8) {
		t.Fatalf("highlight pill left its row mid-glide: got %v want %v", got, wantPill)
	}
	if got := barAt(mid); !closeColor(got, s.RGB(wantBar.R, wantBar.G, wantBar.B), 8) {
		t.Fatalf("highlight bar left its row mid-glide: got %v want %v", got, wantBar)
	}

	tt.Advance(outlineFoldSlide)
	tt.Frame()
	img = tt.Image()
	done, ok := tt.Find("跳到 Gamma")
	if !ok {
		t.Fatal("Gamma row gone after glide")
	}
	if got := pillAt(done); !closeColor(got, s.RGB(wantPill.R, wantPill.G, wantPill.B), 8) {
		t.Fatalf("highlight pill gone after glide: got %v want %v", got, wantPill)
	}
}
