package dbview_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestTableArrowSelectionIMEFirstLetterAndHandoff verifies issue #441:
// navigating to an inline-text cell with arrow keys keeps the OS input method
// active on the grid itself so the very first letter enters IME composition
// (never leaking as a raw ASCII letter), preserves the same native
// TextInputClient throughout composition (so Windows IMM32 / macOS AppKit /
// Linux GTK never cancel the candidate window), and seamlessly hands off to
// CellInput once the phrase commits.
func TestTableArrowSelectionIMEFirstLetterAndHandoff(t *testing.T) {
	st := buildTestStore(t)
	state, tt, _, _, _ := makeTester(t, st)

	// Enter edit on "Alice" and press Esc to place keyboard focus on the table grid.
	if err := tt.Click("Alice"); err != nil {
		t.Fatalf("click Alice failed: %v", err)
	}
	tt.Frame()
	origRow, origCol := state.FocusRow, state.FocusCol
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !state.TableHandle.Focused() {
		t.Fatalf("expected table grid focused after Esc")
	}

	// Move down to the next text cell ("Carol") using arrow keys.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if state.FocusRow != origRow+1 || state.FocusCol != origCol {
		t.Fatalf("expected focus at (%d,%d), got (%d,%d)", origRow+1, origCol, state.FocusRow, state.FocusCol)
	}

	// Before the first keystroke, OS IME must already be active and enabled.
	active, noIM := tt.TextInputActive()
	if !active || noIM {
		t.Fatalf("expected IME active on focused text cell before typing, got active=%v noInputMethod=%v", active, noIM)
	}
	caretBefore, ok := tt.TextCaret()
	if !ok || caretBefore.H <= 0 {
		t.Fatalf("expected valid IME caret rect on focused text cell, got rect=%+v ok=%v", caretBefore, ok)
	}
	gridClient := tt.TextInputState().Client
	if gridClient == nil {
		t.Fatalf("expected non-nil TextInputClient on focused text cell")
	}

	// Simulate Sogou / Pinyin typing the first letter 'n', then 'ni', then 'nihao'.
	tt.Compose("n", 1)
	if state.Editing.Peek() {
		t.Fatalf("must not switch to CellInput mid-composition (would cancel OS IME candidate window)")
	}
	if tt.TextInputState().Client != gridClient {
		t.Fatalf("native TextInputClient changed during first IME keystroke; Windows IMM32 would send CPS_CANCEL")
	}
	if !tt.HasText("n") {
		t.Fatalf("expected in-cell preedit preview 'n', texts=%v", tt.Texts())
	}

	// Arrow keys pressed while composing belong to the IME and must not move grid focus.
	tt.Key(0, ui.KeyDown)
	if state.FocusRow != origRow+1 {
		t.Fatalf("arrow key during composition moved grid row from %d to %d", origRow+1, state.FocusRow)
	}

	tt.Compose("nihao", 5)
	if tt.TextInputState().Client != gridClient {
		t.Fatalf("native TextInputClient changed while updating composition")
	}
	if !tt.HasText("nihao") {
		t.Fatalf("expected in-cell preedit preview 'nihao', texts=%v", tt.Texts())
	}

	// Commit the Chinese phrase; grid hands off cleanly to CellInput with caret at end.
	tt.Type("你好")
	if !state.Editing.Peek() {
		t.Fatalf("expected inline CellInput active after IME commit")
	}
	if state.EditText != "你好" {
		t.Fatalf("expected CellInput text '你好' without leaked first letter, got %q", state.EditText)
	}

	// Continue composing a second word inside CellInput and commit with Enter.
	tt.Compose("shijie", 6)
	tt.Type("世界")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()

	if state.Editing.Peek() {
		t.Fatalf("expected editing finished after Enter")
	}
	if !tt.HasText("你好世界") {
		t.Fatalf("expected committed value '你好世界', texts=%v", tt.Texts())
	}
	if !state.TableHandle.Focused() {
		t.Fatalf("expected grid focus restored after Enter")
	}

	// Verify immediate arrow navigation after IME commit still keeps IME active.
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if state.FocusRow != origRow {
		t.Fatalf("expected KeyUp to move back to row %d, got %d", origRow, state.FocusRow)
	}
	caretAfter, ok := tt.TextCaret()
	if !ok || caretAfter.Y == caretBefore.Y {
		t.Fatalf("expected IME caret Y to track arrow navigation (before=%+v after=%+v ok=%v)", caretBefore, caretAfter, ok)
	}
}

// TestTableIMESegmentedCommitAndEndBeforeReplace tests two native IME wire
// sequences that happen in real Windows IMM32 (Sogou multi-word phrase
// selection: GCS_RESULTSTR + GCS_COMPSTR in the same message) and Linux
// GTK/Fcitx (UnmarkText followed by ReplaceText with the pending range).
func TestTableIMESegmentedCommitAndEndBeforeReplace(t *testing.T) {
	st := buildTestStore(t)
	state, tt, _, _, _ := makeTester(t, st)

	if err := tt.Click("Alice"); err != nil {
		t.Fatalf("click Alice failed: %v", err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Case 1: Windows IMM32 segmented commit — commit "你好" and immediately
	// continue composing "shijie" in the same turn before the frame runs.
	client := tt.TextInputState().Client
	if client == nil {
		t.Fatalf("missing grid TextInputClient")
	}
	client.SetMarkedText(nil, "nihaoshijie", ui.TextInputRange{Start: 11, End: 11})
	tt.Frame()
	if tt.TextInputState().Client != client {
		t.Fatalf("client switched while composing multi-word phrase")
	}

	// Same WM_IME_COMPOSITION message delivers GCS_RESULTSTR="你好" then GCS_COMPSTR="shijie".
	client.ReplaceText(nil, "你好")
	client.SetMarkedText(nil, "shijie", ui.TextInputRange{Start: 6, End: 6})
	tt.Frame()

	if state.Editing.Peek() {
		t.Fatalf("must stay on grid client while second segment 'shijie' is still composing")
	}
	if tt.TextInputState().Client != client {
		t.Fatalf("client switched during segmented commit, which would cancel remaining preedit")
	}
	if !tt.HasText("你好") || !tt.HasText("shijie") {
		t.Fatalf("expected both committed prefix '你好' and remaining preedit 'shijie', texts=%v", tt.Texts())
	}

	// Finish the second segment; now hand off full phrase "你好世界" to CellInput.
	client.ReplaceText(nil, "世界")
	tt.Frame()
	if !state.Editing.Peek() || state.EditText != "你好世界" {
		t.Fatalf("expected handoff to CellInput with '你好世界', editing=%v text=%q", state.Editing.Peek(), state.EditText)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("你好世界") {
		t.Fatalf("expected '你好世界' saved, texts=%v", tt.Texts())
	}

	// Case 2: Linux GTK / Fcitx ordering — UnmarkText (saving pending range)
	// followed immediately by ReplaceText(&pending, "测试") before frame.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	client2 := tt.TextInputState().Client
	if client2 == nil {
		t.Fatalf("missing grid TextInputClient on second row")
	}
	client2.SetMarkedText(nil, "ceshi", ui.TextInputRange{Start: 5, End: 5})
	marked, ok := client2.MarkedRange()
	if !ok || marked.Start != 0 || marked.End != 5 {
		t.Fatalf("unexpected MarkedRange: %+v ok=%v", marked, ok)
	}
	client2.UnmarkText()
	client2.ReplaceText(&marked, "测试")
	tt.Frame()

	if !state.Editing.Peek() || state.EditText != "测试" {
		t.Fatalf("expected exact GTK end-before-replace text '测试', editing=%v text=%q", state.Editing.Peek(), state.EditText)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("测试") {
		t.Fatalf("expected '测试' saved, texts=%v", tt.Texts())
	}
}

// TestTableIMECancelNonTextColsSpaceAndUndo covers cancellation, non-text column
// IME disabling, bare Space preservation, Cmd+Z grid undo, and blur behavior.
func TestTableIMECancelNonTextColsSpaceAndUndo(t *testing.T) {
	st := buildTestStore(t)
	state, tt, _, _, _ := makeTester(t, st)

	if err := tt.Click("Alice"); err != nil {
		t.Fatalf("click Alice failed: %v", err)
	}
	tt.Frame()
	origRow, origCol := state.FocusRow, state.FocusCol
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 1. Start IME composition and cancel it (empty preedit) — original value stays intact.
	tt.Compose("ni", 2)
	if !tt.HasText("ni") {
		t.Fatalf("expected preedit 'ni', texts=%v", tt.Texts())
	}
	tt.Compose("", 0)
	if state.Editing.Peek() {
		t.Fatalf("cancelled preedit must not enter editing mode")
	}
	if !tt.HasText("Alice") {
		t.Fatalf("expected original cell value 'Alice' restored after IME cancel, texts=%v", tt.Texts())
	}
	if !state.TableHandle.Focused() {
		t.Fatalf("expected grid focus preserved after IME cancel")
	}

	// 2. Bare Space on an idle inline-text cell must not wipe the cell value.
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if state.Editing.Peek() || !tt.HasText("Alice") {
		t.Fatalf("bare Space on idle text cell must not wipe 'Alice', editing=%v texts=%v", state.Editing.Peek(), tt.Texts())
	}

	// 3. Moving to a non-text column (Status, col 1) disables OS IME; moving
	// back to Title (col 0) re-enables OS IME.
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatalf("expected IME active on Title column (col 0)")
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if state.FocusCol != 1 {
		t.Fatalf("expected FocusCol=1 (Status), got %d", state.FocusCol)
	}
	if active, _ := tt.TextInputActive(); active {
		t.Fatalf("expected IME inactive on non-inline Status column")
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatalf("expected IME active again after returning to Title column")
	}

	// 4. Grid Cmd+Z undo still works while tableArea holds TextInputClient focus.
	// Move back to Alice, type a replacement, commit, then press Cmd+Z on the grid.
	for state.FocusCol < origCol {
		tt.Key(0, ui.KeyRight)
		tt.Frame()
	}
	for state.FocusRow < origRow {
		tt.Key(0, ui.KeyDown)
		tt.Frame()
	}
	tt.Type("新负责人")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("新负责人") {
		t.Fatalf("expected '新负责人' committed, texts=%v", tt.Texts())
	}
	if !state.TableHandle.Focused() {
		t.Fatalf("expected grid focused before Cmd+Z")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Alice") {
		t.Fatalf("expected Cmd+Z on focused grid to undo back to 'Alice', texts=%v", tt.Texts())
	}

	// 5. Clicking toolbar Search while composing unconfirmed preedit discards
	// the preedit and leaves focus on the Search field (never stealing focus back).
	tt.Compose("ab", 2)
	searchInfo, ok := tt.AccessByRole(ui.RoleButton, "搜索")
	if !ok {
		t.Fatalf("missing toolbar 搜索 button")
	}
	searchPt := ui.Point{X: searchInfo.Bounds.X + searchInfo.Bounds.W/2, Y: searchInfo.Bounds.Y + searchInfo.Bounds.H/2}
	tt.Press(searchPt, 0)
	tt.Frame()
	tt.Release(searchPt)
	tt.Frame()
	tt.Frame()
	if !state.SearchOpen.Peek() || !tt.Focused("搜索记录") {
		t.Fatalf("expected Search open and focused after clicking out of preedit, open=%v focused=%v", state.SearchOpen.Peek(), tt.Focused("搜索记录"))
	}
	if state.Editing.Peek() {
		t.Fatalf("blurring unconfirmed preedit must not start CellInput edit")
	}
	if !tt.HasText("Alice") {
		t.Fatalf("expected original value 'Alice' preserved after blurring unconfirmed preedit, texts=%v", tt.Texts())
	}
}

// TestTableIMESubframeRapidTypingAndSegmentedBlur verifies:
//  1. A second composition starting in the sub-frame gap right after handoff
//     pulls the handed-off text back onto the grid client instead of dropping it.
//  2. Blurring after a partial segment was already committed persists the
//     committed prefix without stealing focus from the clicked control.
//  3. Emoji surrogate pairs in preedit split cleanly on UTF-16 boundaries.
func TestTableIMESubframeRapidTypingAndSegmentedBlur(t *testing.T) {
	st := buildTestStore(t)
	state, tt, _, _, _ := makeTester(t, st)

	if err := tt.Click("Alice"); err != nil {
		t.Fatalf("click Alice failed: %v", err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 1. Rapid consecutive commits in the same turn accumulate into one handoff
	// without losing the second character before CellInput mounts.
	client := tt.TextInputState().Client
	if client == nil {
		t.Fatalf("missing grid TextInputClient")
	}
	client.ReplaceText(nil, "你")
	client.ReplaceText(nil, "好")
	tt.Frame()
	if !state.Editing.Peek() || state.EditText != "你好" {
		t.Fatalf("expected same-turn rapid commits accumulated as '你好', editing=%v text=%q", state.Editing.Peek(), state.EditText)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 2. Emoji surrogate pair preedit (2 UTF-16 units) with caret inside/after.
	client2 := tt.TextInputState().Client
	if client2 == nil {
		t.Fatalf("missing grid TextInputClient after Esc")
	}
	client2.SetMarkedText(nil, "😀中", ui.TextInputRange{Start: 2, End: 2})
	tt.Frame()
	if got, _ := client2.TextForRange(ui.TextInputRange{Start: 0, End: 10}); got != "😀中" {
		t.Fatalf("unexpected TextForRange with surrogate pair: %q", got)
	}
	if sel := client2.Selection(); sel.Range.Start != 2 || sel.Range.End != 2 {
		t.Fatalf("unexpected Selection with surrogate pair: %+v", sel)
	}
	client2.ReplaceText(nil, "😀中文")
	tt.Frame()
	if !state.Editing.Peek() || state.EditText != "😀中文" {
		t.Fatalf("expected '😀中文' in CellInput, editing=%v text=%q", state.Editing.Peek(), state.EditText)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 3. Partial segment committed ("前半"), second segment still composing ("houban"),
	// then user clicks toolbar Search: "前半" persists, "houban" is discarded,
	// and Search keeps focus on the very first click.
	client3 := tt.TextInputState().Client
	if client3 == nil {
		t.Fatalf("missing grid TextInputClient before segmented blur test")
	}
	client3.ReplaceText(nil, "前半")
	client3.SetMarkedText(nil, "houban", ui.TextInputRange{Start: 6, End: 6})
	tt.Frame()

	searchInfo, ok := tt.AccessByRole(ui.RoleButton, "搜索")
	if !ok {
		t.Fatalf("missing toolbar 搜索 button")
	}
	searchPt := ui.Point{X: searchInfo.Bounds.X + searchInfo.Bounds.W/2, Y: searchInfo.Bounds.Y + searchInfo.Bounds.H/2}
	tt.Press(searchPt, 0)
	tt.Frame()
	tt.Release(searchPt)
	tt.Frame()
	tt.Frame()

	if !state.SearchOpen.Peek() || !tt.Focused("搜索记录") {
		t.Fatalf("expected Search open and focused on first click during segmented IME, open=%v focused=%v", state.SearchOpen.Peek(), tt.Focused("搜索记录"))
	}
	if !tt.HasText("前半") || tt.HasText("houban") {
		t.Fatalf("expected committed prefix '前半' saved and unconfirmed 'houban' discarded, texts=%v", tt.Texts())
	}
}

// TestTableIMECandidateRectTracksCellSynchronously verifies the P1 macOS E2E
// finding: BoundsForRange must return the exact focused cell's screen geometry
// immediately after SetMarkedText — BEFORE the next frame layout runs (matching
// AppKit's synchronous firstRectForCharacterRange: call inside interpretKeyEvents:)
// — instead of falling back to the top-left table fallback coordinate.
func TestTableIMECandidateRectTracksCellSynchronously(t *testing.T) {
	st := buildTestStore(t)
	state, tt, _, _, _ := makeTester(t, st)

	if err := tt.Click("Alice"); err != nil {
		t.Fatalf("click Alice failed: %v", err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Move down to Row 2 Owner ("Carol" in default sort order) and record the
	// table area bounds so we can verify candidate coordinates against the cell.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	areaBounds := state.TableHandle.Bounds()
	fallbackX := float64(areaBounds.X + 12)
	fallbackY := float64(areaBounds.Y + 42 + 8)

	row2OwnerCaret, ok := tt.TextCaret()
	if !ok {
		t.Fatalf("expected active IME caret on Row 2 Owner cell")
	}
	if float64(row2OwnerCaret.X) <= fallbackX+150 {
		t.Fatalf("expected Row 2 Owner caret X well to the right of fallback %.1f, got %.1f", fallbackX, row2OwnerCaret.X)
	}

	client := tt.TextInputState().Client
	if client == nil {
		t.Fatalf("missing grid TextInputClient")
	}

	// Synchronously trigger SetMarkedText and query BoundsForRange BEFORE tt.Frame()
	// (the exact AppKit interpretKeyEvents: -> setMarkedText: -> firstRectForCharacterRange: sequence).
	client.SetMarkedText(nil, "n", ui.TextInputRange{Start: 1, End: 1})
	syncBounds, _, ok := client.BoundsForRange(ui.TextInputRange{Start: 0, End: 1})
	if !ok {
		t.Fatalf("BoundsForRange returned ok=false during synchronous SetMarkedText")
	}
	if syncBounds.X <= fallbackX+150 || syncBounds.Y <= fallbackY+20 {
		t.Fatalf("synchronous BoundsForRange fell back near table top-left (got %+v, fallback=(%.1f,%.1f), expected near %+v)",
			syncBounds, fallbackX, fallbackY, row2OwnerCaret)
	}
	if syncBounds.H < 24 {
		t.Fatalf("expected BoundsForRange height to cover inline edit box (~32 DIP), got %.1f", syncBounds.H)
	}

	// Subsequent preedit updates must keep the exact same cell coordinates.
	client.SetMarkedText(nil, "nihao", ui.TextInputRange{Start: 5, End: 5})
	syncBounds2, _, ok := client.BoundsForRange(ui.TextInputRange{Start: 0, End: 5})
	if !ok || syncBounds2.X != syncBounds.X || syncBounds2.Y != syncBounds.Y {
		t.Fatalf("preedit update shifted candidate anchor: first=%+v second=%+v ok=%v", syncBounds, syncBounds2, ok)
	}
	tt.Frame()
	afterFrameCaret, ok := tt.TextCaret()
	if !ok || float64(afterFrameCaret.X) != syncBounds.X || float64(afterFrameCaret.Y) != syncBounds.Y {
		t.Fatalf("post-frame caret %+v diverged from synchronous bounds %+v", afterFrameCaret, syncBounds)
	}

	// Cancel and move up + Home to Row 1 Title column; verify Title column gets
	// its own Row 1 X/Y (smaller X and smaller Y than Row 2 Owner).
	tt.Compose("", 0)
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	tt.Key(0, ui.KeyHome)
	tt.Frame()

	titleClient := tt.TextInputState().Client
	titleClient.SetMarkedText(nil, "g", ui.TextInputRange{Start: 1, End: 1})
	titleBounds, _, ok := titleClient.BoundsForRange(ui.TextInputRange{Start: 0, End: 1})
	if !ok {
		t.Fatalf("Title BoundsForRange returned ok=false")
	}
	if titleBounds.X >= syncBounds.X-150 {
		t.Fatalf("expected Title column X (%.1f) well left of Owner column X (%.1f)", titleBounds.X, syncBounds.X)
	}
	if titleBounds.Y >= syncBounds.Y-15 {
		t.Fatalf("expected Row 1 Title Y (%.1f) above Row 2 Owner Y (%.1f)", titleBounds.Y, syncBounds.Y)
	}
}

func TestTableIMEReplacesMiddleOfCell(t *testing.T) {
	for _, action := range []string{"commit", "unmark", "cancel", "blur"} {
		t.Run(action, func(t *testing.T) {
			state, tt, _, _, _ := makeTester(t, buildTestStore(t))
			if err := tt.Click("Alice"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			client := tt.TextInputState().Client
			if client == nil {
				t.Fatal("expected the grid input client")
			}

			// Reconvert a word before a suffix in the same input turn.
			client.ReplaceText(nil, "😀中后")
			client.SetMarkedText(&ui.TextInputRange{Start: 2, End: 3}, "xin", ui.TextInputRange{Start: 3, End: 3})
			tt.Frame()
			if got, _ := client.TextForRange(ui.TextInputRange{End: 10}); got != "😀xin后" {
				t.Fatalf("composition moved the suffix: %q", got)
			}
			if mark, ok := client.MarkedRange(); !ok || mark.Start != 2 || mark.End != 5 || client.Selection().Caret() != 5 {
				t.Fatalf("wrong UTF-16 range: mark=%+v selection=%+v", mark, client.Selection())
			}
			if !tt.HasText("后") {
				t.Fatal("missing suffix in the in-cell preview")
			}
			switch action {
			case "cancel":
				client.SetMarkedText(nil, "", ui.TextInputRange{})
				tt.Frame()
				if state.EditText != "😀中后" {
					t.Fatalf("cancel lost committed text: %q", state.EditText)
				}
				return
			case "blur":
				if err := tt.Click("搜索"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Frame()
				if !tt.HasText("😀中后") {
					t.Fatalf("blur lost committed text: %v", tt.Texts())
				}
				return
			case "unmark":
				client.SetMarkedText(nil, "新", ui.TextInputRange{Start: 1, End: 1})
				client.UnmarkText()
			case "commit":
				if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
					saveDBViewSnapshot(t, filepath.Join(dir, "table-ime-replacement.png"), tt)
				}
				client.ReplaceText(nil, "新")
			}
			tt.Frame()
			if !state.Editing.Peek() || state.EditText != "😀新后" {
				t.Fatalf("handoff text = %q", state.EditText)
			}
			tt.Type("字")
			if state.EditText != "😀新字后" {
				t.Fatalf("caret moved past suffix at handoff: %q", state.EditText)
			}
		})
	}
}
