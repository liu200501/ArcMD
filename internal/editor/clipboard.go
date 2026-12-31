package editor

import (
	"encoding/json"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const fragmentFormat transfer.Format = "application/vnd.arcmd.document+json"
const fragmentEscapesFormat transfer.Format = "application/vnd.arcmd.escapes+json"

func encodeFragmentEscapes(doc *document.Document) []byte {
	if doc == nil {
		return nil
	}
	var m map[int][]int
	for i, leaf := range doc.Leaves() {
		if leaf.Block == nil || len(leaf.Block.MarkdownEscapes) == 0 {
			continue
		}
		if m == nil {
			m = make(map[int][]int)
		}
		m[i] = leaf.Block.MarkdownEscapes
	}
	if len(m) == 0 {
		return nil
	}
	data, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return data
}

func applyFragmentEscapes(doc *document.Document, data []byte) {
	if doc == nil || len(data) == 0 {
		return
	}
	var m map[int][]int
	if err := json.Unmarshal(data, &m); err != nil || len(m) == 0 {
		return
	}
	leaves := doc.Leaves()
	for i, esc := range m {
		if i < 0 || i >= len(leaves) || len(esc) == 0 {
			continue
		}
		b := leaves[i].Block
		if b == nil || literalBlock(b.Kind) {
			continue
		}
		textLen := len(b.Text())
		var valid []int
		for _, pos := range esc {
			if pos >= 0 && pos < textLen {
				valid = append(valid, pos)
			}
		}
		if len(valid) > 0 {
			slices.Sort(valid)
			b.MarkdownEscapes = slices.Compact(valid)
		}
	}
}

func (e *Editor) copySelection(write func(string)) {
	// Read-only pages strip formatting and copy rendered plain text. Editing
	// copies the Markdown source (code stays verbatim) as plain text so pasting
	// elsewhere brings the original syntax rather than rendered styling.
	if e.ReadOnly {
		e.copyPlainSelection(write)
		return
	}
	r := e.Selection().Range
	if r.Start == r.End {
		return
	}
	slice := strings.ReplaceAll(e.slice(r.Start, r.End), "\u2028", "\n")
	fragment := e.Engine.Fragment()
	fragment.ImportSource = ""
	e.writePlainClipboard(e.copySourceText(r, fragment, slice), write)
}

func (e *Editor) copySourceText(r ui.TextInputRange, fragment *document.Document, slice string) string {
	a, z := e.LeafAt(r.Start), e.LeafAt(r.End)
	if literalBlock(a.Block.Kind) {
		return slice
	}
	if a.Block == z.Block && (a.Block.Kind == "cell" || inlineLiteralRuns(a.Block, r.Start-a.Start, r.End-a.Start)) {
		return e.slicePlainText(r, a)
	}
	if tableID, cr, ok := e.cellRange(); ok {
		if table := e.blockByID(tableID); table != nil {
			return exportCellRangePlainText(table, cr)
		}
	}
	if !rich(fragment) {
		if a.Block == z.Block {
			return e.slicePlainTextWithEscapes(r, a)
		}
		return plainFragmentTextWithEscapes(fragment)
	}
	return trimNewline(ExportMarkdown(fragment))
}

func (e *Editor) copyPlainSelection(write func(string)) {
	r := e.Selection().Range
	if r.Start == r.End {
		return
	}
	slice := strings.ReplaceAll(e.slice(r.Start, r.End), "\u2028", "\n")
	fragment := e.Engine.Fragment()
	fragment.ImportSource = ""
	e.writePlainClipboard(e.selectionPlainText(r, fragment, slice), write)
}

func runsPlainText(runs []document.Run) string {
	return strings.ReplaceAll(document.RunsVisibleText(runs), "\u2028", "\n")
}

func runsPlainTextWithEscapes(runs []document.Run, escapes []int) string {
	if len(escapes) == 0 {
		return runsPlainText(runs)
	}
	var out strings.Builder
	byteOff := 0
	for _, r := range runs {
		if r.IsImage() {
			out.WriteString(strings.ReplaceAll(r.Image.Alt, "\u2028", "\n"))
			byteOff += len(r.Text)
			continue
		}
		s := r.Text
		sub := document.SliceEscapes(escapes, byteOff, byteOff+len(s))
		if len(sub) == 0 {
			out.WriteString(strings.ReplaceAll(s, "\u2028", "\n"))
		} else {
			pos := 0
			for _, at := range sub {
				if at < pos || at >= len(s) {
					continue
				}
				out.WriteString(strings.ReplaceAll(s[pos:at], "\u2028", "\n"))
				out.WriteByte('\\')
				pos = at
			}
			out.WriteString(strings.ReplaceAll(s[pos:], "\u2028", "\n"))
		}
		byteOff += len(s)
	}
	return out.String()
}

func (e *Editor) slicePlainText(r ui.TextInputRange, a document.Leaf) string {
	sub := document.SliceRuns(a.Block.Runs, max(0, r.Start-a.Start), max(0, min(a.End, r.End)-a.Start))
	return runsPlainText(sub)
}

func (e *Editor) slicePlainTextWithEscapes(r ui.TextInputRange, a document.Leaf) string {
	if len(a.Block.MarkdownEscapes) == 0 {
		return e.slicePlainText(r, a)
	}
	fromU16 := max(0, r.Start-a.Start)
	toU16 := max(0, min(a.End, r.End)-a.Start)
	sub := document.SliceRuns(a.Block.Runs, fromU16, toU16)
	raw := a.Block.Text()
	subEsc := document.SliceEscapes(a.Block.MarkdownEscapes, document.ByteOffset(raw, fromU16), document.ByteOffset(raw, toU16))
	return runsPlainTextWithEscapes(sub, subEsc)
}

func (e *Editor) clipboardPlainText(r ui.TextInputRange, fragment *document.Document, slice string) string {
	if e.copyPlainText {
		return e.selectionPlainText(r, fragment, slice)
	}
	a, z := e.LeafAt(r.Start), e.LeafAt(r.End)
	if literalBlock(a.Block.Kind) {
		return slice
	}
	// Copying inside a single table cell or inline code/keycap span puts the
	// literal characters on the plain-text pasteboard so passwords, identifiers,
	// and commands paste into chat apps, terminals, and login inputs without
	// Markdown backslash escapes or wrapper markup.
	if a.Block == z.Block && (a.Block.Kind == "cell" || inlineLiteralRuns(a.Block, r.Start-a.Start, r.End-a.Start)) {
		return e.slicePlainText(r, a)
	}
	if tableID, cr, ok := e.cellRange(); ok {
		if table := e.blockByID(tableID); table != nil {
			return exportCellRangePlainText(table, cr)
		}
	}
	if !rich(fragment) {
		if a.Block == z.Block {
			return e.slicePlainTextWithEscapes(r, a)
		}
		return plainFragmentTextWithEscapes(fragment)
	}
	return trimNewline(ExportMarkdown(fragment))
}

func (e *Editor) selectionPlainText(r ui.TextInputRange, fragment *document.Document, slice string) string {
	a, z := e.LeafAt(r.Start), e.LeafAt(r.End)
	if a.Block == z.Block && a.Block.Kind != "rule" && !isAtomicVisualBlock(a.Block) {
		if literalBlock(a.Block.Kind) {
			return slice
		}
		return e.slicePlainText(r, a)
	}
	if tableID, cr, ok := e.cellRange(); ok {
		if table := e.blockByID(tableID); table != nil {
			return exportCellRangePlainText(table, cr)
		}
	}
	return exportFragmentPlainText(fragment)
}

type plainTextItem struct {
	text        string
	isList      bool
	isEmptyPara bool
}

func exportFragmentPlainText(doc *document.Document) string {
	return formatFragmentPlainText(doc, false)
}

func plainFragmentTextWithEscapes(doc *document.Document) string {
	return formatFragmentPlainText(doc, true)
}

func formatFragmentPlainText(doc *document.Document, keepEscapes bool) string {
	if doc == nil {
		return ""
	}
	var items []plainTextItem
	collectPlainTextBlocks(doc.Blocks, &items, keepEscapes)
	var out strings.Builder
	seenContent := false
	for i, it := range items {
		if i > 0 {
			switch {
			case it.isEmptyPara:
				out.WriteByte('\n')
			case items[i-1].isEmptyPara:
				if seenContent {
					out.WriteString("\n\n")
				} else {
					out.WriteByte('\n')
				}
			case items[i-1].isList && it.isList:
				out.WriteByte('\n')
			default:
				out.WriteString("\n\n")
			}
		}
		if !it.isEmptyPara {
			seenContent = true
		}
		out.WriteString(it.text)
	}
	return out.String()
}

func exportFragmentPlainBlocksForPaste(doc *document.Document) string {
	if doc == nil {
		return ""
	}
	var items []plainTextItem
	collectPlainTextBlocks(doc.Blocks, &items, false)
	var out strings.Builder
	for i, it := range items {
		if i > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(it.text)
	}
	return out.String()
}

func collectPlainTextBlocks(blocks []*document.Block, out *[]plainTextItem, keepEscapes bool) {
	for _, b := range blocks {
		if b == nil || b.Kind == "rule" || isAtomicVisualBlock(b) {
			continue
		}
		if b.IsQuoteContainer() {
			collectPlainTextBlocks(b.Children, out, keepEscapes)
			continue
		}
		switch b.Kind {
		case "table":
			if len(b.Children) == 0 {
				continue
			}
			maxCols := 0
			for _, row := range b.Children {
				if len(row.Children) > maxCols {
					maxCols = len(row.Children)
				}
			}
			if maxCols == 0 {
				continue
			}
			t := exportCellRangePlainText(b, document.CellRange{
				Row0: 0, Col0: 0,
				Row1: len(b.Children) - 1, Col1: maxCols - 1,
			})
			if t != "" {
				*out = append(*out, plainTextItem{text: t})
			}
		case "columns":
			for _, col := range b.Children {
				collectPlainTextBlocks(col.Children, out, keepEscapes)
			}
		case "image":
			if alt := strings.ReplaceAll(b.Text(), "\u2028", "\n"); alt != "" {
				*out = append(*out, plainTextItem{text: alt})
			}
		case "toggle":
			text := runsPlainText(b.Runs)
			if keepEscapes {
				text = runsPlainTextWithEscapes(b.Runs, b.MarkdownEscapes)
			}
			*out = append(*out, plainTextItem{
				text: text,
			})
			if len(b.Children) > 0 {
				collectPlainTextBlocks(b.Children, out, keepEscapes)
			}
		default:
			isList := b.Kind == "bullet" || b.Kind == "numbered" || b.Kind == "task"
			text := runsPlainText(b.Runs)
			if keepEscapes && !literalBlock(b.Kind) {
				text = runsPlainTextWithEscapes(b.Runs, b.MarkdownEscapes)
			}
			*out = append(*out, plainTextItem{
				text:        text,
				isList:      isList,
				isEmptyPara: isPlainEmptyParagraph(b),
			})
		}
	}
}

func (e *Editor) writePlainClipboard(text string, write func(string)) {

	if e.services != nil {
		e.services.Clipboard().SetData(transfer.New(transfer.NewItem(
			transfer.Bytes(transfer.Text, []byte(text)),
		)))
		return
	}
	if write != nil {
		write(text)
	}
}

func inlineLiteralRuns(b *document.Block, from, to int) bool {
	runs := document.SliceRuns(b.Runs, max(0, from), max(0, to))
	if len(runs) == 0 {
		return false
	}
	for _, r := range runs {
		if !r.Style.Code && !r.Style.Kbd {
			return false
		}
	}
	return true
}

func exportCellRangePlainText(table *document.Block, cr document.CellRange) string {
	covered := document.CoveredCells(table)
	var rows []string
	for ri := max(0, cr.Row0); ri <= min(cr.Row1, len(table.Children)-1); ri++ {
		row := table.Children[ri]
		var cols []string
		for ci := max(0, cr.Col0); ci <= min(cr.Col1, len(row.Children)-1); ci++ {
			cell := row.Children[ci]
			if covered[cell] {
				cols = append(cols, "")
				continue
			}
			cols = append(cols, runsPlainText(cell.Runs))
		}
		rows = append(rows, strings.Join(cols, "\t"))
	}
	return strings.Join(rows, "\n")
}

func trimNewline(s string) string { return strings.TrimSuffix(s, "\n") }

// writeClipboard offers a fragment, encoded as data, with its text,
// Markdown and HTML. When CopyPlainText is enabled, Markdown and HTML are
// omitted so external apps (including rich editors) paste plain text while
// ArcMD itself still restores formatting via fragmentFormat.
func (e *Editor) writeClipboard(fragment *document.Document, data, text string) {
	reps := []transfer.Representation{
		transfer.Bytes(fragmentFormat, []byte(data)),
		transfer.Bytes(transfer.Text, []byte(text)),
	}
	if escData := encodeFragmentEscapes(fragment); len(escData) > 0 {
		reps = append(reps, transfer.Bytes(fragmentEscapesFormat, escData))
	}
	if !e.copyPlainText {
		reps = append(reps,
			transfer.Bytes(transfer.Markdown, []byte(ExportMarkdown(fragment))),
			transfer.Bytes(transfer.HTML, []byte(ExportHTML(fragment))),
		)
	}
	e.services.Clipboard().SetData(transfer.New(transfer.NewItem(reps...)))
}

func (e *Editor) pastePlainSelection(read func() string) {
	if e.ReadOnly {
		return
	}
	offered := e.services.Clipboard().Formats()
	hasFragment := len(offered) == 0 || slices.Contains(offered, fragmentFormat)
	if hasFragment {
		if data, err := e.services.Clipboard().Data(fragmentFormat).Read(fragmentFormat); err == nil && len(data) > 0 && len(data) < 16<<20 {
			if doc, err := document.Decode(string(data)); err == nil {
				e.UnmarkText()
				e.clearBlocks()
				targetKind := e.Engine.LeafAt(min(e.Anchor, e.Caret)).Block.Kind
				var plain string
				if len(doc.Blocks) == 1 && !isAtomicVisualBlock(doc.Blocks[0]) && literalBlock(doc.Blocks[0].Kind) {
					plain = strings.ReplaceAll(doc.VisiblePlainText(), "\u2028", "\n")
				} else if literalBlock(targetKind) || targetKind == "cell" {
					plain = exportFragmentPlainText(doc)
				} else {
					plain = exportFragmentPlainBlocksForPaste(doc)
				}
				e.editImageCaption()
				e.Buffer.ReplaceText(nil, plain)
				return
			}
		}
	}
	e.UnmarkText()
	e.clearBlocks()
	e.editImageCaption()
	e.Buffer.ReplaceText(nil, read())
}

func (e *Editor) pasteSelection(read func() string) {
	if e.ReadOnly {
		return
	}
	e.UnmarkText()
	kind := e.Engine.LeafAt(e.Caret).Block.Kind
	inLiteral := kind == "code" || kind == "raw" || kind == "math"
	offered := e.services.Clipboard().Formats()
	hasFormat := func(f transfer.Format) bool {
		return len(offered) == 0 || slices.Contains(offered, f)
	}
	readFormat := func(f transfer.Format) ([]byte, bool) {
		if !hasFormat(f) {
			return nil, false
		}
		b, err := e.services.Clipboard().Data(f).Read(f)
		return b, err == nil && len(b) > 0
	}

	if data, ok := readFormat(fragmentFormat); ok && len(data) < 16<<20 {
		if doc, err := document.Decode(string(data)); err == nil {
			if inLiteral {
				plain := doc.VisiblePlainText()
				if kind == "code" {
					plain = e.autoFormatCodePaste(plain)
				}
				e.Buffer.ReplaceText(nil, plain)
				return
			}
			if escData, ok := readFormat(fragmentEscapesFormat); ok && len(escData) < 4<<20 {
				applyFragmentEscapes(doc, escData)
			}
			e.UnmarkText()
			e.Engine.Paste(doc)
			e.sync()
			return
		}
	}
	// Files copied in Finder go in as dropped at the caret.
	if e.dropFiles != nil && hasFormat(transfer.FileList) {
		if files, err := e.services.Clipboard().Data(transfer.FileList).Files(); err == nil && len(files) > 0 {
			e.UnmarkText()
			e.dropFiles(files, -1)
			return
		}
	}

	// Read structured text formats before deciding whether a clipboard PNG is
	// an actual picture (screenshot, browser "Copy Image", chat image, Excel
	// chart) or a fallback bitmap snapshot attached alongside spreadsheet or
	// office content (Excel, WPS, Numbers, LibreOffice Calc, Word).
	var htmlStr string
	htmlSubstantive := false
	if data, ok := readFormat(transfer.HTML); ok && len(data) < 8<<20 {
		htmlStr = string(data)
		htmlSubstantive = htmlHasNonImageContent(htmlStr)
	}
	mdBytes, hasMD := readFormat(transfer.Markdown)
	if hasMD && len(mdBytes) >= 8<<20 {
		mdBytes, hasMD = nil, false
	}
	text := read()
	if sel := e.Selection().Range; e.inImageDestination(sel.Start, sel.End) && text != "" && !strings.ContainsAny(text, "\r\n") {
		// Pasting a URL into an image destination supplies the address itself.
		// Keep the enclosing pair tracked until the user accepts its closer.
		e.ReplaceText(nil, text)
		return
	}
	style := e.Engine.CurrentStyle()
	literalInline := kind == "cell" || style.Code || style.Kbd
	canPasteMarkdown := !literalBlock(kind) && !literalInline
	// A pasted Windows absolute path becomes a link before any rich HTML or
	// bitmap snapshot the source app put beside it; chat apps often include
	// styled HTML with a copied path.
	if canPasteMarkdown && style.Link == "" && len(text) < 8<<20 {
		if label, link, ok := pastedLocalPathLink(text); ok {
			e.pasteLocalPathLink(label, link, style)
			return
		}
	}
	hasPNG := e.pasteImage != nil && hasFormat(transfer.PNG)
	if hasPNG && !htmlSubstantive && !hasMD && !isSpreadsheetPlainText(text) {
		// Browsers and chat apps often place a static 1-frame PNG snapshot
		// alongside an HTML <img src="...gif"> when copying an animated GIF.
		// Prefer the local .gif file or remote .gif URL when available so the
		// animation is not flattened to a still PNG.
		skipStaticPNG := false
		if htmlStr != "" && !inLiteral {
			if localGIF, isLocal, isRemote := htmlSingleGIFRef(htmlStr); isLocal {
				if e.dropFiles != nil {
					if info, err := os.Stat(localGIF); err == nil && info.Mode().IsRegular() {
						e.UnmarkText()
						e.dropFiles([]string{localGIF}, -1)
						return
					}
				}
			} else if isRemote {
				skipStaticPNG = true
			}
		}
		if !skipStaticPNG {
			if png, ok := readFormat(transfer.PNG); ok {
				e.UnmarkText()
				e.pasteImage(png)
				return
			}
		}
	}
	if hasMD && kind != "code" && kind != "raw" && !literalInline {
		text = string(mdBytes)
	}
	// Handle the callout before the rich-HTML path: a copied Markdown fragment
	// often also carries HTML, which would otherwise bypass the callout and
	// spill the blocks beside it.
	if style.Link == "" && e.Anchor == e.Caret && e.Engine.CaretCallout() != nil {
		if doc := calloutMarkdownPaste(text); doc != nil {
			e.UnmarkText()
			if e.Engine.PasteInCallout(doc) {
				e.sync()
				return
			}
		}
	}
	// A complete display formula copied from a chat or Markdown document
	// is math even when the clipboard also offers a styled HTML code block.
	// A formula editor accepts the body alone; other literal contexts keep
	// the text, including its delimiters.
	if !inLiteral && !literalInline {
		if doc := pastedMath(text); doc != nil {
			e.UnmarkText()
			e.Engine.Paste(doc)
			e.sync()
			return
		}
	} else if kind == "math" && !style.Code {
		if doc := pastedMath(text); doc != nil && len(doc.Blocks) == 1 && doc.Blocks[0].Kind == "math" {
			e.ReplaceText(nil, doc.Blocks[0].Text())
			return
		}
	}
	// Rich text from a browser, spreadsheet or another editor keeps its
	// structure; HTML that holds only plain text pastes as the text. Inside a
	// code block, if plain text lost leading indentation, recover it from HTML.
	if htmlStr != "" {
		doc := ImportHTML(htmlStr)
		if !inLiteral {
			if singleCell, ok := unwrapSingleCellTable(doc); ok {
				e.UnmarkText()
				e.Engine.Paste(singleCell)
				e.sync()
				return
			}
			if rich(doc) {
				if canPasteMarkdown && style.Link == "" && e.Anchor == e.Caret && len(doc.Blocks) == 1 && doc.Blocks[0].Kind == "paragraph" && len(doc.Blocks[0].Runs) == 1 && webURL(text) {
					run := doc.Blocks[0].Runs[0]
					if run.Style.Link == text && run.Text == text && !run.IsImage() && run.Style.Web == (document.WebLink{}) {
						e.pasteWebURL(text, run.Style)
						return
					}
				}
				if canPasteMarkdown {
					doc = markdownFromClipboardCode(doc, text, hasMD)
				}
				e.UnmarkText()
				e.Engine.Paste(doc)
				e.sync()
				return
			}
		} else if kind == "code" && strings.ContainsRune(text, '\n') && !hasIndentedLine(text) {
			if htmlText := doc.PlainText(); hasIndentedLine(htmlText) && sameTrimmedLines(text, htmlText) {
				if strings.HasSuffix(normalizeLineBreaks(text), "\n") && !strings.HasSuffix(htmlText, "\n") {
					text = htmlText + "\n"
				} else {
					text = htmlText
				}
			}
		}
	}
	if canPasteMarkdown && len(text) < 8<<20 {
		// Rows copied from a spreadsheet, as tab-separated lines.
		if doc := tabTable(text); doc != nil {
			e.UnmarkText()
			e.Engine.Paste(doc)
			e.sync()
			return
		}
		if hasPNG {
			if doc := singleRowTabTable(text); doc != nil {
				e.UnmarkText()
				e.Engine.Paste(doc)
				e.sync()
				return
			}
		}
		if !inLiteral && style.Link == "" && e.Anchor == e.Caret && webURL(text) {
			e.pasteWebURL(text, style)
			return
		}
		doc := ImportMarkdown(text)
		if e.pasteEscape(text, doc, style) {
			return
		}
		if rich(doc) || (hasMD && hasMarkdownEscapes(doc)) {
			if rich(doc) {
				e.keepSingleLineNumberedInHeading(text, doc)
			}
			e.UnmarkText()
			e.Engine.Paste(doc)
			e.sync()
			return
		}
	}
	if kind == "code" {
		text = e.autoFormatCodePaste(text)
	}
	e.editImageCaption()
	e.Buffer.ReplaceText(nil, text)
	if kind == "code" {
		// A snippet pasted into a code block that still has no language gets
		// one guessed from what was pasted.
		if leaf := e.Engine.LeafAt(e.Caret); leaf.Block != nil {
			e.autoDetectCodeLanguageForce(leaf.Block.ID)
		}
	}
}

// keepSingleLineNumberedInHeading keeps a single-line plain-text paste such as
// "11. Title" inside a heading instead of replacing the heading with an
// ordered list item, while preserving inline formatting parsed after the prefix.
func (e *Editor) keepSingleLineNumberedInHeading(text string, doc *document.Document) {
	if doc == nil || len(doc.Blocks) != 1 {
		return
	}
	b := doc.Blocks[0]
	if b.Kind != "numbered" || len(b.Children) > 0 {
		return
	}
	a, z := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
	startLeaf := e.Engine.LeafAt(a)
	endLeaf := e.Engine.LeafAt(z)
	if startLeaf.Block.Kind != "heading" || startLeaf.Block.ID != endLeaf.Block.ID {
		return
	}
	line := strings.TrimRight(text, "\r\n")
	if strings.ContainsAny(line, "\r\n") {
		return
	}
	prefix, ok := numberedListMarkerPrefix(line)
	if !ok {
		return
	}
	b.Kind = "paragraph"
	b.Start = 0
	b.Indent = 0
	b.Runs = document.Compact(append([]document.Run{{Text: prefix}}, b.Runs...))
}

func numberedListMarkerPrefix(line string) (string, bool) {
	i := 0
	for i < len(line) && line[i] == ' ' && i < 3 {
		i++
	}
	start := i
	for i < len(line) && isASCIIDigit(line[i]) && i-start < 9 {
		i++
	}
	if i == start || i >= len(line) || (line[i] != '.' && line[i] != ')') {
		return "", false
	}
	i++
	if i < len(line) && line[i] != ' ' && line[i] != '\t' {
		return "", false
	}
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return line[:i], true
}

// Match one escaped non-ASCII UTF-8 character at a time. Keep ASCII escapes
// such as %2F and %26 intact so the label still shows URL boundaries.
var escapedURLRune = regexp.MustCompile(`(?i)%[c-f][0-9a-f](?:%[89ab][0-9a-f]){1,3}`)

func safeDecodedURLRune(r rune) bool {
	if !unicode.IsPrint(r) || r == utf8.RuneError {
		return false
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r) {
		return false
	}
	switch r {
	case 0x034F, 0x115F, 0x1160, 0x2800, 0x3164, 0xFFA0, // invisible filler / blank glyphs
		0x2044, 0x2215, 0xFF0F, 0xFF20, 0xFF1F, 0xFF03: // URL separator homoglyphs (⁄ ∕ ／ ＠ ？ ＃)
		return false
	}
	if (r >= 0xFE00 && r <= 0xFE0F) || (r >= 0xE0100 && r <= 0xE01EF) {
		return false
	}
	return true
}

func pastedURLLabel(text string) string {
	if !strings.Contains(text, "%") || (!strings.HasPrefix(text, "https://") && !strings.HasPrefix(text, "http://")) {
		return text
	}
	if end, ok := scanMarkdownBareURL(text, 0); !ok || end != len(text) {
		return text
	}
	u, err := url.Parse(text)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return text
	}
	// Never percent-decode the scheme/authority (hostname) to prevent visual host spoofing.
	schemeEnd := strings.Index(text, "://") + 3
	suffixRel := strings.IndexAny(text[schemeEnd:], "/?#")
	if suffixRel < 0 {
		return text
	}
	authority := text[:schemeEnd+suffixRel]
	if strings.Contains(authority, "%") {
		return text
	}
	suffix := text[schemeEnd+suffixRel:]
	decodedSuffix := escapedURLRune.ReplaceAllStringFunc(suffix, func(s string) string {
		decoded, err := url.PathUnescape(s)
		r, size := utf8.DecodeRuneInString(decoded)
		if err != nil || size != len(decoded) || !safeDecodedURLRune(r) {
			return s
		}
		return decoded
	})
	return authority + decodedSuffix
}

// Some editors offer both Markdown and an HTML code block displaying its
// source. With only plain text, promote a standalone Markdown image when
// pasting into prose.
func markdownFromClipboardCode(html *document.Document, source string, hasMarkdown bool) *document.Document {
	if len(source) >= 8<<20 || len(html.Blocks) != 1 {
		return html
	}
	b := html.Blocks[0]
	switch b.Kind {
	case "code":
		lang := normalizeLexLang(b.Language)
		if lang != langPlain && lang != langMarkdown {
			return html
		}
	case "paragraph":
		if !hasMarkdown || len(b.Runs) == 0 {
			return html
		}
		for _, r := range b.Runs {
			if !r.Style.Code || r.Style.Link != "" {
				return html
			}
		}
	default:
		return html
	}
	if !hasMarkdown && !strings.HasPrefix(strings.TrimSpace(source), "![") {
		return html
	}
	if trimNewline(normalizeLineBreaks(b.Text())) != trimNewline(normalizeLineBreaks(source)) {
		return html
	}
	md := ImportMarkdown(source)
	if hasMarkdown || len(md.Blocks) == 1 && md.Blocks[0].Kind == "image" {
		return md
	}
	return html
}

func isSpreadsheetPlainText(text string) bool {
	return tabTable(text) != nil || singleRowTabTable(text) != nil
}

// unwrapSingleCellTable turns a pasted 1x1 HTML table (such as a single cell
// copied from Excel) into a paragraph with that cell's runs so pasting a single
// value into prose or another cell does not insert a 1x1 table or stray newline.
func unwrapSingleCellTable(doc *document.Document) (*document.Document, bool) {
	if doc == nil || len(doc.Blocks) != 1 || doc.Blocks[0].Kind != "table" {
		return nil, false
	}
	t := doc.Blocks[0]
	if len(t.Children) != 1 || len(t.Children[0].Children) != 1 {
		return nil, false
	}
	cell := t.Children[0].Children[0]
	p := document.NewBlock("paragraph", "")
	if len(cell.Runs) > 0 {
		p.Runs = document.Compact(cell.Runs)
	}
	out := document.New()
	out.Blocks = []*document.Block{p}
	return out, true
}

// HTML and delimited tables bypass Markdown import. Convert complete TeX
// spans to the editor's inline syntax without interpreting the rest of the
// cell as Markdown or changing an existing formula or code sample.
func pastedCellText(s string) string {
	if !strings.Contains(s, `\(`) && !strings.Contains(s, `\[`) {
		return s
	}
	var out strings.Builder
	last := 0
	for i := 0; i+1 < len(s); {
		switch s[i] {
		case '`':
			i, _ = scanMarkdownBackticks(s, i)
		case '$':
			if z, ok := scanMarkdownInlineDollar(s, i); ok {
				i = z + 1
			} else {
				i++
			}
		case '\\':
			open := s[i+1]
			i += 2
			if open != '(' && open != '[' {
				continue
			}
			k := findInlineBracketMathClose(s[i:], open)
			if k < 0 {
				continue
			}
			body := strings.TrimSpace(s[i : i+k])
			if body != "" && !strings.ContainsAny(s[i:i+k], "\r\n\u2028") {
				out.WriteString(s[last : i-2])
				out.WriteByte('$')
				out.WriteString(body)
				out.WriteByte('$')
				last = i + k + 2
			}
			i += k + 2
		default:
			i++
		}
	}
	if last == 0 {
		return s
	}
	out.WriteString(s[last:])
	return out.String()
}

// pastedMath only opts plain clipboard text into Markdown import when a
// complete display formula exists. Unfinished delimiters, currency and
// dollar signs in fenced code keep the ordinary paste behavior.
func pastedMath(source string) *document.Document {
	if len(source) > 8<<20 || !strings.Contains(source, "$$") && !strings.Contains(source, `\[`) {
		return nil
	}
	parsed := parser.Parse(source)
	found := false
	for i := 1; i < parsed.Block(0).Next; i++ {
		b := parsed.Block(i)
		if b.Kind == parser.MathBlock {
			if b.Open {
				return nil
			}
			found = true
		}
	}
	if !found {
		return nil
	}
	return ImportMarkdown(source)
}

func hasMarkdownEscapes(doc *document.Document) bool {
	if doc == nil {
		return false
	}
	var walk func([]*document.Block) bool
	walk = func(blocks []*document.Block) bool {
		for _, b := range blocks {
			if b == nil {
				continue
			}
			if len(b.MarkdownEscapes) > 0 {
				return true
			}
			for _, r := range b.Runs {
				if r.Style.NoMath {
					return true
				}
			}
			if walk(b.Children) {
				return true
			}
		}
		return false
	}
	return walk(doc.Blocks)
}

// rich reports whether a document holds more than plain paragraphs of
// plain text, worth pasting as structure.
func rich(doc *document.Document) bool {
	for _, b := range doc.Blocks {
		if b.Kind != "paragraph" || b.Align != "" || b.Indent != 0 || b.Background != "" || len(b.Comments) > 0 {
			return true
		}
		for _, r := range b.Runs {
			if r.IsImage() {
				return true
			}
			s := r.Style
			s.NoMath = false
			if s != (document.Style{}) {
				return true
			}
		}
	}
	return false
}

func normalizeLineBreaks(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// calloutMarkdownPaste turns text pasted into a callout into the blocks it
// becomes there. Plain single-line text returns nil (ordinary typing/paste
// already stays inside the callout); Markdown blocks such as a heading or a
// list are returned even when the source is one line.
func calloutMarkdownPaste(text string) *document.Document {
	if len(text) >= 8<<20 {
		return nil
	}
	norm := normalizeLineBreaks(text)
	hasNewline := strings.Contains(norm, "\n")
	doc := ImportMarkdown(norm)
	if len(doc.Blocks) == 1 && doc.Blocks[0].Kind == "paragraph" && !doc.Blocks[0].IsQuoteContainer() {
		if !hasNewline {
			if !rich(doc) {
				return nil
			}
		} else {
			// CommonMark reads plain lines as one paragraph with soft breaks; a
			// callout keeps them as separate paragraphs, as typing lines does.
			doc = calloutPasteLines(norm)
		}
	}
	if len(doc.Blocks) == 0 {
		return nil
	}
	for _, b := range doc.Blocks {
		if !calloutKeepsBlock(b) {
			return nil
		}
	}
	return doc
}

// calloutPasteLines splits plain lines into the paragraphs they would be if
// typed one per line, keeping each line's inline formatting and heading level.
func calloutPasteLines(text string) *document.Document {
	out := document.New()
	out.Blocks = nil
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		sub := ImportMarkdown(line)
		if len(sub.Blocks) == 1 && calloutKeepsBlock(sub.Blocks[0]) {
			out.Blocks = append(out.Blocks, sub.Blocks[0])
			continue
		}
		out.Blocks = append(out.Blocks, document.NewBlock("paragraph", line))
	}
	return out
}

// calloutKeepsBlock reports whether a pasted block can live inside a callout
// and still round-trip through Markdown, whose alert syntax carries text,
// headings, lists and quotes.
func calloutKeepsBlock(b *document.Block) bool {
	if b == nil {
		return false
	}
	if b.IsQuoteContainer() {
		return true
	}
	switch b.Kind {
	case "paragraph", "heading", "bullet", "numbered", "task", "quote":
		return true
	}
	return false
}

func hasIndentedLine(s string) bool {
	for _, line := range strings.Split(normalizeLineBreaks(s), "\n") {
		if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') && strings.TrimLeft(line, " \t") != "" {
			return true
		}
	}
	return false
}

func sameTrimmedLines(a, b string) bool {
	na := strings.TrimSuffix(normalizeLineBreaks(a), "\n")
	nb := strings.TrimSuffix(normalizeLineBreaks(b), "\n")
	al := strings.Split(na, "\n")
	bl := strings.Split(nb, "\n")
	if len(al) != len(bl) {
		return false
	}
	for i := range al {
		if strings.TrimLeft(al[i], " \t") != strings.TrimLeft(bl[i], " \t") {
			return false
		}
	}
	return true
}
