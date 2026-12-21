package app

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/spacefs"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const qaMarkdownExtensions = parser.GFM | parser.ExtMath | parser.ExtDollarMath | parser.ExtAlerts | parser.ExtFootnotes

type qaRun struct {
	text                 string
	weight               int
	italic, strike, code bool
	underline, kbd       bool
	sup, sub, mark       bool
	url                  string
	wikiTarget           string
	math                 string
	footnote             string
	imageURL             string
	imageAlt             string
	pending              bool
	cites                []agent.Citation
	partID               int
	claimID              int
}

type qaCell struct {
	runs  []qaRun
	align parser.Align
}

// Keep the incremental CommonMark tree, including its healed streaming tail.
// Completed blocks keep their runs and animation clocks across appends.
func (v *qaTurnView) parse(answer string, streaming bool) {
	if v.source == answer && v.streaming == streaming {
		return
	}
	old := make(map[int]qaBlock, len(v.blocks))
	if strings.HasPrefix(answer, v.source) {
		for _, b := range v.blocks {
			old[b.start] = b
		}
	}
	if v.doc == nil {
		v.doc = parser.New(qaMarkdownExtensions)
	}
	v.doc.SetStreaming(streaming)
	v.doc.Set(answer)
	v.source, v.streaming = answer, streaming
	v.tailUnits = 0
	for i := range v.doc.Children(0) {
		b := v.doc.Block(i)
		v.tailUnits = 0
		for _, r := range answer[b.Start:b.End] {
			v.tailUnits++
			if r > 0xffff {
				v.tailUnits++
			}
		}
	}
	tableSeq := 0
	blocks := qaBuildBlocks(v.doc, answer, 0, 0, 0, "", old, &tableSeq, streaming, 0)
	nextPart := 1
	qaAssignCitationParts(blocks, &nextPart)
	v.numbers, v.refs, v.byNum, v.enrichedFor = map[string]int{}, nil, nil, ""
	qaCollectRenderedCitations(blocks, v.numbers, &v.refs)
	v.blocks = blocks
}

func qaCollectRenderedCitations(blocks []qaBlock, numbers map[string]int, refs *[]citeRef) {
	recordRuns := func(runs []qaRun) {
		for _, r := range runs {
			for _, ci := range r.cites {
				key := citeKey(ci)
				if numbers[key] == 0 {
					n := len(*refs) + 1
					numbers[key] = n
					*refs = append(*refs, citeRef{
						n:      n,
						cite:   ci,
						title:  vault.Title(ci.Path),
						folder: docFolderBreadcrumb(ci.Path),
					})
				}
			}
		}
	}
	for i := range blocks {
		b := &blocks[i]
		recordRuns(b.runs)
		for ci := range b.cells {
			recordRuns(b.cells[ci].runs)
		}
		if len(b.children) > 0 {
			qaCollectRenderedCitations(b.children, numbers, refs)
		}
	}
}

func qaAssignCitationParts(blocks []qaBlock, nextPart *int) {
	for i := range blocks {
		b := &blocks[i]
		base := *nextPart
		if b.partCount > 0 {
			if delta := *nextPart - b.partBase; delta != 0 {
				if len(b.runs) > 0 {
					b.runs = offsetRunCitationIDs(b.runs, delta, b.reused)
				}
				for ci := range b.cells {
					b.cells[ci].runs = offsetRunCitationIDs(b.cells[ci].runs, delta, b.reused)
				}
				b.partBase = *nextPart
			}
			*nextPart += b.partCount
		}
		if len(b.children) > 0 {
			qaAssignCitationParts(b.children, nextPart)
			// Propagate the starting citation ID to container blocks so
			// qaAnswerRow's DynamicOn notices upstream citation shifts.
			if b.partCount == 0 && *nextPart > base {
				b.partBase = base
				b.partCount = *nextPart - base
			}
		}
	}
}

func qaChildOldMap(old map[int]qaBlock, start int, kind qaBlockKind) map[int]qaBlock {
	if old == nil {
		return nil
	}
	prev, ok := old[start]
	if !ok || prev.kind != kind || len(prev.children) == 0 {
		return nil
	}
	m := make(map[int]qaBlock, len(prev.children))
	for _, ch := range prev.children {
		m[ch.start] = ch
	}
	return m
}

// Details bodies have their own Markdown tree. Bound reparsing of deeply
// nested HTML and show the remaining source verbatim when the limit is hit.
func qaParseSubBlocks(src string, streaming bool, old map[int]qaBlock, nesting int) []qaBlock {
	if nesting >= 24 {
		return []qaBlock{{kind: qaCodeBlock, language: "html", text: src, raw: src, end: len(src), fade: &qaFade{}}}
	}
	doc := parser.New(qaMarkdownExtensions)
	doc.SetStreaming(streaming)
	doc.Set(src)
	tableSeq := 0
	return qaBuildBlocks(doc, src, 0, 0, 0, "", old, &tableSeq, streaming, nesting+1)
}

func qaParseInlineRuns(text string) []qaRun {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	doc := parser.New(qaMarkdownExtensions)
	doc.Set(trimmed)
	var out []qaRun
	for i := range doc.Children(0) {
		node := doc.Block(i)
		switch node.Kind {
		case parser.Paragraph, parser.Heading:
			runs, _ := qaMarkdownRuns(doc.Inlines(i))
			if len(out) > 0 && len(runs) > 0 {
				out = append(out, qaRun{text: "\n"})
			}
			out = append(out, runs...)
		case parser.MathBlock:
			if len(out) > 0 {
				out = append(out, qaRun{text: "\n"})
			}
			texSrc := strings.TrimSpace(doc.Lines(i))
			if texSrc != "" {
				out = append(out, qaRun{math: texSrc, text: texSrc})
			}
		default:
			raw := strings.TrimSpace(trimmed[node.Start:node.End])
			if raw != "" {
				if len(out) > 0 {
					out = append(out, qaRun{text: "\n"})
				}
				out = append(out, qaRun{text: raw})
			}
		}
	}
	if len(out) == 0 {
		return []qaRun{{text: trimmed}}
	}
	return out
}

func qaBuildBlocks(doc *parser.Document, source string, parent, depth, quoteDepth int, marker string, old map[int]qaBlock, tableSeq *int, streaming bool, nesting int) []qaBlock {
	var childrenIdx []int
	for index := range doc.Children(parent) {
		childrenIdx = append(childrenIdx, index)
	}
	blocks := make([]qaBlock, 0, len(childrenIdx))
	for ci := 0; ci < len(childrenIdx); ci++ {
		index := childrenIdx[ci]
		node := doc.Block(index)
		raw := ""
		if node.Start >= 0 && node.End <= len(source) && node.Start <= node.End {
			raw = source[node.Start:node.End]
		}
		b := qaBlock{
			start:      node.Start,
			end:        node.End,
			indent:     depth,
			quoteDepth: quoteDepth,
			marker:     marker,
			raw:        raw,
		}
		switch node.Kind {
		case parser.Quote:
			if node.Alert != parser.NoAlert {
				b.kind = qaAlert
				b.alert = node.Alert
				childOld := qaChildOldMap(old, b.start, qaAlert)
				b.children = qaBuildBlocks(doc, source, index, 0, 0, "", childOld, tableSeq, streaming, nesting)
				b.text = strings.TrimSpace(raw)
				b.fade = reuseQAFade(old, b.start)
				blocks = append(blocks, b)
				marker = ""
				continue
			}
			sub := qaBuildBlocks(doc, source, index, depth, quoteDepth+1, marker, old, tableSeq, streaming, nesting)
			blocks = append(blocks, sub...)
			if len(sub) > 0 {
				marker = ""
			}
			continue
		case parser.List:
			number := node.Number
			for item := range doc.Children(index) {
				mark := "•"
				if depth%2 == 1 {
					mark = "◦"
				}
				if node.Ordered {
					mark = strconv.Itoa(number) + "."
					number++
				}
				switch doc.Block(item).Task {
				case parser.Unchecked:
					mark = "☐"
				case parser.Checked:
					mark = "☑"
				}
				sub := qaBuildBlocks(doc, source, item, depth+1, quoteDepth, mark, old, tableSeq, streaming, nesting)
				blocks = append(blocks, sub...)
			}
			marker = ""
			continue
		case parser.Paragraph, parser.Heading:
			in := doc.Inlines(index)
			b.revision = doc.Block(index).Revision()
			b.text = strings.TrimSpace(doc.Lines(index))
			if marker != "" {
				b.kind = qaListItem
			} else if depth > 0 {
				b.kind = qaParagraph
				b.listCont = true
			} else if quoteDepth > 0 {
				b.kind = qaQuote
			}
			if node.Kind == parser.Heading {
				b.kind = qaHeading
				lvl := max(1, min(6, node.Level))
				b.size = []float32{19.25, 17.5, 15.75, 14.875, 14, 14}[lvl-1]
			}
			if prev, ok := old[b.start]; ok && prev.revision == b.revision && prev.kind == b.kind && prev.text == b.text && prev.quoteDepth == b.quoteDepth && prev.indent == b.indent && prev.listCont == b.listCont {
				b.runs = prev.runs
				b.partBase = prev.partBase
				b.partCount = prev.partCount
				b.reused = true
			} else {
				b.runs, b.partCount = qaMarkdownRuns(in)
				b.partBase = 1
			}
		case parser.MathBlock:
			b.kind = qaMathBlock
			b.open = node.Open
			b.text = strings.TrimSpace(doc.Lines(index))
			if marker == "" && depth > 0 {
				b.listCont = true
			}
		case parser.CodeBlock:
			b.kind, b.language = qaCodeBlock, node.Language()
			b.open = node.Open
			b.text = doc.Lines(index)
			if !node.Open {
				b.text = strings.TrimSuffix(b.text, "\n")
			}
			if marker == "" && depth > 0 {
				b.listCont = true
			}
		case parser.HTMLBlock:
			htmlText := doc.Lines(index)
			if isQAHTMLCommentBlock(htmlText) {
				continue
			}
			if summary, rest, defOpen, ok := parseQADetailsOpenTag(htmlText); ok {
				endIdx := -1
				trailingAfterClose := ""
				detailsDepth := 1
				var innerParts []string
				if strings.TrimSpace(rest) != "" {
					beforeClose, afterClose, nextDepth, closed := scanQADetailsSegment(rest, detailsDepth)
					detailsDepth = nextDepth
					if closed {
						if strings.TrimSpace(beforeClose) != "" {
							innerParts = append(innerParts, beforeClose)
						}
						trailingAfterClose = afterClose
						endIdx = ci
					} else {
						innerParts = append(innerParts, rest)
					}
				}
				for j := ci + 1; endIdx < 0 && j < len(childrenIdx); j++ {
					jn := doc.Block(childrenIdx[j])
					jRaw := ""
					if jn.Start >= 0 && jn.End <= len(source) && jn.Start <= jn.End {
						jRaw = source[jn.Start:jn.End]
					}
					if jn.Kind == parser.HTMLBlock {
						seg := doc.Lines(childrenIdx[j])
						if summary == "" && detailsDepth == 1 && len(innerParts) == 0 {
							if s2, afterSum, okSum := parseQASummaryTag(seg); okSum {
								summary = s2
								seg = afterSum
							}
						}
						beforeClose, afterClose, nextDepth, closed := scanQADetailsSegment(seg, detailsDepth)
						detailsDepth = nextDepth
						if closed {
							if strings.TrimSpace(beforeClose) != "" {
								innerParts = append(innerParts, beforeClose)
							}
							trailingAfterClose = afterClose
							endIdx = j
							break
						}
						if strings.TrimSpace(seg) != "" {
							innerParts = append(innerParts, seg)
						}
						continue
					}
					innerParts = append(innerParts, jRaw)
				}
				if endIdx >= 0 || streaming {
					if endIdx >= 0 {
						en := doc.Block(childrenIdx[endIdx])
						b.end = en.End
						if b.start >= 0 && b.end <= len(source) && b.start <= b.end {
							b.raw = source[b.start:b.end]
						}
						ci = endIdx
					} else {
						b.open = true
						if len(childrenIdx) > 0 {
							en := doc.Block(childrenIdx[len(childrenIdx)-1])
							b.end = en.End
							if b.start >= 0 && b.end <= len(source) && b.start <= b.end {
								b.raw = source[b.start:b.end]
							}
						}
						ci = len(childrenIdx) - 1
					}
					b.kind = qaDetails
					b.summary = summary
					b.detailsOpen = defOpen
					joined := strings.TrimSpace(strings.Join(innerParts, "\n\n"))
					b.text = joined
					if joined != "" {
						var childOld map[int]qaBlock
						if old != nil {
							if prev, ok := old[b.start]; ok && prev.kind == qaDetails && strings.HasPrefix(joined, prev.text) {
								childOld = qaChildOldMap(old, b.start, qaDetails)
							}
						}
						b.children = qaParseSubBlocks(joined, b.open, childOld, nesting)
					}
					if marker == "" && depth > 0 {
						b.listCont = true
					}
					b.fade = reuseQAFade(old, b.start)
					blocks = append(blocks, b)
					if trailing := strings.TrimSpace(trailingAfterClose); trailing != "" {
						extra := qaParseSubBlocks(trailing, streaming, nil, nesting)
						for ei := range extra {
							extra[ei].indent += depth
							extra[ei].quoteDepth += quoteDepth
							if depth > 0 {
								extra[ei].listCont = true
							}
						}
						blocks = append(blocks, extra...)
					}
					marker = ""
					continue
				}
			}
			b.kind, b.language = qaCodeBlock, "html"
			b.text = strings.TrimSuffix(htmlText, "\n")
			if marker == "" && depth > 0 {
				b.listCont = true
			}
		case parser.FootnoteDefinition:
			b.kind = qaFootnoteDef
			b.label = node.Label()
			childOld := qaChildOldMap(old, b.start, qaFootnoteDef)
			b.children = qaBuildBlocks(doc, source, index, 0, 0, "", childOld, tableSeq, streaming, nesting)
			b.text = strings.TrimSpace(raw)
			b.fade = reuseQAFade(old, b.start)
			blocks = append(blocks, b)
			marker = ""
			continue
		case parser.ThematicBreak:
			b.kind = qaRule
		case parser.Table:
			*tableSeq++
			tKey := *tableSeq
			var rows []qaBlock
			maxCols := 0
			for row := range doc.Children(index) {
				rn := doc.Block(row)
				tr := qaBlock{
					kind:       qaTableRow,
					start:      rn.Start,
					end:        rn.End,
					header:     rn.Header,
					indent:     depth,
					quoteDepth: quoteDepth,
					listCont:   marker == "" && depth > 0,
					tableKey:   tKey,
					partBase:   1,
				}
				for cell := range doc.Children(row) {
					align := parser.AlignNone
					if len(tr.cells) < len(node.Align) {
						align = node.Align[len(tr.cells)]
					}
					cRuns, cParts := qaMarkdownRuns(doc.Inlines(cell))
					if cParts > 0 && tr.partCount > 0 {
						cRuns = offsetRunCitationIDs(cRuns, tr.partCount, false)
					}
					tr.partCount += cParts
					tr.cells = append(tr.cells, qaCell{cRuns, align})
				}
				if len(tr.cells) > maxCols {
					maxCols = len(tr.cells)
				}
				if tr.start >= 0 && tr.end <= len(source) && tr.start <= tr.end {
					tr.text = source[tr.start:tr.end]
				}
				tr.raw = tr.text
				rows = append(rows, tr)
			}
			// Four-column source comparisons use compact, responsive citation
			// buttons. Keep them all reachable without panning at large text sizes.
			compactCitations := maxCols == 4 && slices.ContainsFunc(rows, func(row qaBlock) bool { return row.partCount > 0 })
			if maxCols >= qaWideTableMinCols || (maxCols == 4 && !compactCitations) {
				rowOld := qaChildOldMap(old, node.Start, qaWideTable)
				for ri := range rows {
					rows[ri].fade = reuseQAFade(rowOld, rows[ri].start)
				}
				tb := qaBlock{
					kind:       qaWideTable,
					start:      node.Start,
					end:        node.End,
					indent:     depth,
					quoteDepth: quoteDepth,
					listCont:   marker == "" && depth > 0,
					tableKey:   tKey,
					raw:        raw,
					text:       raw,
					children:   rows,
					fade:       reuseQAFade(old, node.Start),
				}
				blocks = append(blocks, tb)
			} else {
				for ri := range rows {
					rows[ri].fade = reuseQAFade(old, rows[ri].start)
				}
				blocks = append(blocks, rows...)
			}
			marker = ""
			continue
		default:
			continue
		}
		b.fade = reuseQAFade(old, b.start)
		blocks = append(blocks, b)
		marker = "" // a continuation paragraph has no second bullet
	}
	return blocks
}

func reuseQAFade(old map[int]qaBlock, start int) *qaFade {
	if old != nil {
		if prev, ok := old[start]; ok && prev.fade != nil {
			return prev.fade
		}
	}
	return &qaFade{}
}

func isQAHTMLCommentBlock(s string) bool {
	t := strings.TrimSpace(s)
	return strings.HasPrefix(t, "<!--") && skipLeadingWSAndComments(t) == len(t)
}

func lowerASCIIByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func hasPrefixFoldASCII(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		if lowerASCIIByte(s[i]) != lowerASCIIByte(prefix[i]) {
			return false
		}
	}
	return true
}

// indexFoldASCII finds the first byte offset of ASCII-only needle in s using
// ASCII case-insensitive comparison. Because only ASCII bytes are compared,
// returned offsets are always exact valid UTF-8 byte indices into s.
func indexFoldASCII(s, needle string) int {
	n := len(needle)
	if n == 0 {
		return 0
	}
	if len(s) < n {
		return -1
	}
	first := lowerASCIIByte(needle[0])
	for i := 0; i <= len(s)-n; i++ {
		if lowerASCIIByte(s[i]) != first {
			continue
		}
		match := true
		for j := 1; j < n; j++ {
			if lowerASCIIByte(s[i+j]) != lowerASCIIByte(needle[j]) {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func isHTMLTagNameEnd(ch byte) bool {
	return ch == '>' || ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '/'
}

func hasOpenHTMLAttr(tagHeader string) bool {
	// Scan attributes after "<details" while skipping quoted values so
	// class="not open" or data-state="open" never triggers open=true.
	i := len("<details")
	for i < len(tagHeader) {
		for i < len(tagHeader) && (tagHeader[i] == ' ' || tagHeader[i] == '\t' || tagHeader[i] == '\n' || tagHeader[i] == '\r' || tagHeader[i] == '/') {
			i++
		}
		if i >= len(tagHeader) || tagHeader[i] == '>' {
			return false
		}
		nameStart := i
		for i < len(tagHeader) && !isHTMLTagNameEnd(tagHeader[i]) && tagHeader[i] != '=' {
			i++
		}
		if name := tagHeader[nameStart:i]; len(name) == 4 && hasPrefixFoldASCII(name, "open") {
			return true
		}
		for i < len(tagHeader) && (tagHeader[i] == ' ' || tagHeader[i] == '\t' || tagHeader[i] == '\n' || tagHeader[i] == '\r') {
			i++
		}
		if i < len(tagHeader) && tagHeader[i] == '=' {
			i++
			for i < len(tagHeader) && (tagHeader[i] == ' ' || tagHeader[i] == '\t' || tagHeader[i] == '\n' || tagHeader[i] == '\r') {
				i++
			}
			if i < len(tagHeader) && (tagHeader[i] == '"' || tagHeader[i] == '\'') {
				quote := tagHeader[i]
				i++
				for i < len(tagHeader) && tagHeader[i] != quote {
					i++
				}
				if i < len(tagHeader) {
					i++
				}
			} else {
				for i < len(tagHeader) && !isHTMLTagNameEnd(tagHeader[i]) {
					i++
				}
			}
		}
	}
	return false
}

func parseQADetailsOpenTag(htmlText string) (summary, rest string, openAttr, ok bool) {
	t := htmlText[skipLeadingWSAndComments(htmlText):]
	if !hasPrefixFoldASCII(t, "<details") {
		return "", "", false, false
	}
	if len(t) > len("<details") && !isHTMLTagNameEnd(t[len("<details")]) {
		return "", "", false, false
	}
	gt := strings.IndexByte(t, '>')
	if gt < 0 {
		return "", "", false, false
	}
	openAttr = hasOpenHTMLAttr(t[:gt+1])
	after := t[gt+1:]
	if s, afterSum, hasSum := parseQASummaryTag(after); hasSum {
		return s, afterSum, openAttr, true
	}
	return "", after, openAttr, true
}

// skipLeadingWSAndComments advances past ASCII whitespace and HTML comments so
// direct-child tag matching (e.g. <summary> directly under <details>) never
// skips over outer prose or nested <details> blocks.
func skipLeadingWSAndComments(s string) int {
	pos := 0
	for pos < len(s) {
		for pos < len(s) && (s[pos] == ' ' || s[pos] == '\t' || s[pos] == '\n' || s[pos] == '\r') {
			pos++
		}
		if strings.HasPrefix(s[pos:], "<!--") {
			end := strings.Index(s[pos+4:], "-->")
			if end < 0 {
				return pos
			}
			pos += 4 + end + 3
			continue
		}
		break
	}
	return pos
}

func parseQASummaryTag(s string) (summary, after string, ok bool) {
	start := skipLeadingWSAndComments(s)
	if !hasPrefixFoldASCII(s[start:], "<summary") {
		return "", s, false
	}
	tagEnd := start + len("<summary")
	if tagEnd < len(s) && !isHTMLTagNameEnd(s[tagEnd]) {
		return "", s, false
	}
	openEnd := strings.IndexByte(s[start:], '>')
	if openEnd < 0 {
		return "", s, false
	}
	contentStart := start + openEnd + 1
	closeRel := indexFoldASCII(s[contentStart:], "</summary>")
	if closeRel < 0 {
		return "", s, false
	}
	summary = strings.TrimSpace(s[contentStart : contentStart+closeRel])
	after = s[contentStart+closeRel+len("</summary>"):]
	return summary, after, true
}

// scanQADetailsSegment tracks nested <details> / </details> depth across s and
// returns the content before the matching outer </details> (and any trailing
// text after it) once depth drops to 0.
func scanQADetailsSegment(s string, depth int) (before, after string, nextDepth int, closed bool) {
	pos := 0
	for pos < len(s) {
		openRel := indexFoldASCII(s[pos:], "<details")
		closeRel := indexFoldASCII(s[pos:], "</details>")
		if openRel < 0 && closeRel < 0 {
			return s, "", depth, false
		}
		if openRel >= 0 && (closeRel < 0 || openRel < closeRel) {
			abs := pos + openRel
			nameEnd := abs + len("<details")
			if nameEnd < len(s) && !isHTMLTagNameEnd(s[nameEnd]) {
				pos = nameEnd
				continue
			}
			gt := strings.IndexByte(s[abs:], '>')
			if gt < 0 {
				return s, "", depth, false
			}
			depth++
			pos = abs + gt + 1
			continue
		}
		abs := pos + closeRel
		depth--
		if depth <= 0 {
			return s[:abs], s[abs+len("</details>"):], 0, true
		}
		pos = abs + len("</details>")
	}
	return s, "", depth, false
}

func offsetRunCitationIDs(runs []qaRun, delta int, clone bool) []qaRun {
	if delta == 0 {
		return runs
	}
	out := runs
	if clone {
		out = slices.Clone(runs)
	}
	for i := range out {
		if out[i].partID > 0 {
			out[i].partID += delta
		}
		if out[i].claimID > 0 {
			out[i].claimID += delta
		}
	}
	return out
}

func qaMarkdownRuns(in []parser.Inline) ([]qaRun, int) {
	var out []qaRun
	appendTextWithWiki := func(text string, style qaRun) {
		if text == "" {
			return
		}
		if style.code || style.url != "" || style.math != "" || style.imageURL != "" {
			style.text = text
			out = append(out, style)
			return
		}
		pos := 0
		for pos < len(text) {
			openIdx := strings.Index(text[pos:], "[[")
			if openIdx < 0 {
				break
			}
			absOpen := pos + openIdx
			closeIdx := strings.Index(text[absOpen+2:], "]]")
			if closeIdx < 0 {
				break
			}
			absClose := absOpen + 2 + closeIdx
			inner := text[absOpen+2 : absClose]
			if strings.ContainsAny(inner, "\r\n[]") {
				run := style
				run.text = text[pos : absOpen+2]
				out = append(out, run)
				pos = absOpen + 2
				continue
			}
			target, label := inner, inner
			if pipe := strings.IndexByte(inner, '|'); pipe >= 0 {
				target = inner[:pipe]
				label = inner[pipe+1:]
			}
			target = strings.TrimSpace(target)
			label = strings.TrimSpace(label)
			if label == "" {
				label = target
			}
			if target == "" {
				run := style
				run.text = text[pos : absClose+2]
				out = append(out, run)
				pos = absClose + 2
				continue
			}
			if absOpen > pos {
				run := style
				run.text = text[pos:absOpen]
				out = append(out, run)
			}
			run := style
			run.text = label
			run.wikiTarget = target
			out = append(out, run)
			pos = absClose + 2
		}
		if pos < len(text) {
			style.text = text[pos:]
			out = append(out, style)
		}
	}
	add := func(text string, style qaRun) {
		if text == "" {
			return
		}
		// Citations are the app's extension, kept as an interactive inline
		// object. Code, math, images and destinations are never interpreted as citations.
		pos := 0
		if !style.code && style.url == "" && style.math == "" && style.imageURL == "" {
			for _, ci := range agent.Citations(text) {
				if ci.Start > pos {
					appendTextWithWiki(text[pos:ci.Start], style)
				}
				run := style
				run.text, run.cites = text[ci.Start:ci.End], []agent.Citation{ci}
				out = append(out, run)
				pos = ci.End
			}
		}
		if pos < len(text) {
			appendTextWithWiki(text[pos:], style)
		}
	}
	type htmlState struct {
		kbd, sup, sub, mark, underline, bold, italic, strike int
	}
	var hState htmlState
	applyHTMLStyle := func(s qaRun) qaRun {
		if hState.kbd > 0 {
			s.kbd = true
		}
		if hState.sup > 0 {
			s.sup = true
		}
		if hState.sub > 0 {
			s.sub = true
		}
		if hState.mark > 0 {
			s.mark = true
		}
		if hState.underline > 0 {
			s.underline = true
		}
		if hState.bold > 0 {
			s.weight = 600
		}
		if hState.italic > 0 {
			s.italic = true
		}
		if hState.strike > 0 {
			s.strike = true
		}
		return s
	}
	handleInlineHTML := func(raw string, s qaRun) {
		t := strings.TrimSpace(raw)
		if t == "" {
			return
		}
		if strings.HasPrefix(t, "<!--") && strings.HasSuffix(t, "-->") {
			return
		}
		lower := strings.ToLower(t)
		if lower == "<br>" || lower == "<br/>" || lower == "<br />" {
			add("\n", applyHTMLStyle(s))
			return
		}
		if !strings.HasPrefix(lower, "<") || !strings.HasSuffix(lower, ">") {
			add(raw, applyHTMLStyle(s))
			return
		}
		inner := strings.TrimSpace(lower[1 : len(lower)-1])
		closing := strings.HasPrefix(inner, "/")
		if closing {
			inner = strings.TrimSpace(inner[1:])
		}
		if sp := strings.IndexAny(inner, " \t\n\r/"); sp >= 0 {
			inner = inner[:sp]
		}
		delta := 1
		if closing {
			delta = -1
		}
		adj := func(v *int) {
			*v = max(0, *v+delta)
		}
		switch inner {
		case "kbd":
			adj(&hState.kbd)
		case "sup":
			adj(&hState.sup)
		case "sub":
			adj(&hState.sub)
		case "mark":
			adj(&hState.mark)
		case "u":
			adj(&hState.underline)
		case "b", "strong":
			adj(&hState.bold)
		case "i", "em":
			adj(&hState.italic)
		case "s", "del":
			adj(&hState.strike)
		default:
			add(raw, applyHTMLStyle(s))
		}
	}
	collectPlain := func(start, end int) string {
		var sb strings.Builder
		for i := start; i < end; i++ {
			switch in[i].Kind {
			case parser.Text, parser.Code, parser.Math:
				sb.WriteString(in[i].Text)
			case parser.SoftBreak:
				sb.WriteByte(' ')
			}
		}
		return strings.TrimSpace(sb.String())
	}
	var walk func(int, int, qaRun)
	walk = func(start, end int, style qaRun) {
		for i := start; i < end; {
			n := in[i]
			next := min(end, max(i+1, n.Next))
			s := style
			switch n.Kind {
			case parser.Strong:
				s.weight = 600
			case parser.Emphasis:
				s.italic = true
			case parser.Strikethrough:
				s.strike = true
			case parser.Code:
				s.code = true
			case parser.Link:
				s.url, s.pending = n.Dest, n.Pending
			case parser.Math:
				texSrc := strings.TrimSpace(n.Text)
				if texSrc != "" {
					run := applyHTMLStyle(s)
					run.math = texSrc
					run.text = texSrc
					out = append(out, run)
				}
				i = next
				continue
			case parser.FootnoteRef:
				label := strings.TrimSpace(n.Text)
				if label != "" {
					run := applyHTMLStyle(s)
					run.footnote = label
					run.text = label
					out = append(out, run)
				}
				i = next
				continue
			case parser.Image:
				alt := collectPlain(i+1, next)
				run := applyHTMLStyle(s)
				run.imageURL = n.Dest
				run.imageAlt = alt
				run.text = alt
				run.pending = n.Pending
				out = append(out, run)
				i = next
				continue
			case parser.HTML:
				handleInlineHTML(n.Text, s)
				i = next
				continue
			}
			if next > i+1 {
				walk(i+1, next, s)
			} else {
				text := n.Text
				switch n.Kind {
				case parser.SoftBreak:
					text = " "
				case parser.LineBreak:
					text = "\n"
				}
				add(text, applyHTMLStyle(s))
			}
			i = next
		}
	}
	walk(0, len(in), qaRun{})
	return finalizeCitationRuns(out)
}

func (r qaRun) isSpecialInline() bool {
	return r.math != "" || r.imageURL != "" || r.footnote != "" || r.wikiTarget != ""
}

func isCitationSeparator(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch r {
		case ' ', '\t', ',', '，', '、', ';', '；':
		default:
			return false
		}
	}
	return true
}

func appendUniqueCitations(dst, src []agent.Citation) []agent.Citation {
	for _, ci := range src {
		k := citeKey(ci)
		dup := false
		for _, ex := range dst {
			if citeKey(ex) == k {
				dup = true
				break
			}
		}
		if !dup {
			dst = append(dst, ci)
		}
	}
	return dst
}

// finalizeCitationRuns merges adjacent/comma-separated citations into one chip,
// trims horizontal whitespace directly before a chip, and tags the supporting
// sentence or clause before each chip with a local 1-based partID/claimID.
func finalizeCitationRuns(in []qaRun) ([]qaRun, int) {
	if len(in) == 0 {
		return nil, 0
	}
	// 1. Merge adjacent citations (including "[A], [B]" / "[A] [B]").
	merged := make([]qaRun, 0, len(in))
	for i := 0; i < len(in); i++ {
		r := in[i]
		if len(r.cites) == 0 {
			if i+1 < len(in) && len(in[i+1].cites) > 0 && len(merged) > 0 && len(merged[len(merged)-1].cites) > 0 &&
				!r.code && r.url == "" && !r.isSpecialInline() && isCitationSeparator(r.text) {
				// Skip separator between two citation chips.
				continue
			}
			merged = append(merged, r)
			continue
		}
		if len(merged) > 0 && len(merged[len(merged)-1].cites) > 0 {
			last := &merged[len(merged)-1]
			last.cites = appendUniqueCitations(last.cites, r.cites)
			continue
		}
		r.cites = slices.Clone(r.cites)
		merged = append(merged, r)
	}

	// 2. Trim trailing horizontal spaces immediately before any citation chip.
	cleaned := make([]qaRun, 0, len(merged))
	for i := 0; i < len(merged); i++ {
		r := merged[i]
		if len(r.cites) > 0 {
			for len(cleaned) > 0 {
				prev := &cleaned[len(cleaned)-1]
				if len(prev.cites) > 0 || prev.code || prev.isSpecialInline() {
					break
				}
				prev.text = strings.TrimRight(prev.text, " \t")
				if prev.text == "" {
					cleaned = cleaned[:len(cleaned)-1]
					continue
				}
				break
			}
		}
		cleaned = append(cleaned, r)
	}

	// 3. Assign local partIDs and split/tag the supporting claim before each chip.
	out := make([]qaRun, 0, len(cleaned)+4)
	partID := 0
	segStart := 0
	afterPrevCite := false
	for _, r := range cleaned {
		if len(r.cites) == 0 {
			out = append(out, r)
			continue
		}
		partID++
		claimStart := segStart
		// Skip leading whitespace and, right after a previous chip, leading
		// clause/sentence punctuation so it stays un-highlighted.
		for claimStart < len(out) {
			txt := out[claimStart].text
			if out[claimStart].code || out[claimStart].url != "" || out[claimStart].isSpecialInline() {
				break
			}
			cut := leadingNonClaimOffset(txt, afterPrevCite)
			if cut == 0 {
				break
			}
			if cut == len(txt) {
				// Keep the leading delimiter run un-highlighted and continue.
				claimStart++
				continue
			}
			prefix := out[claimStart]
			prefix.text = txt[:cut]
			rest := out[claimStart]
			rest.text = txt[cut:]
			out = slices.Insert(out, claimStart+1, rest)
			out[claimStart] = prefix
			claimStart++
			break
		}

		// Split at the last sentence boundary inside [claimStart, len(out))
		// so prior sentences in the same paragraph do not light up.
		splitIdx, splitByte := findLastSentenceBoundary(out[claimStart:])
		if splitIdx >= 0 {
			absIdx := claimStart + splitIdx
			txt := out[absIdx].text
			if splitByte == len(txt) {
				claimStart = absIdx + 1
			} else if splitByte > 0 {
				prefix := out[absIdx]
				prefix.text = txt[:splitByte]
				rest := out[absIdx]
				rest.text = txt[splitByte:]
				out = slices.Insert(out, absIdx+1, rest)
				out[absIdx] = prefix
				claimStart = absIdx + 1
			}
		}

		for j := claimStart; j < len(out); j++ {
			if len(out[j].cites) == 0 {
				out[j].claimID = partID
			}
		}

		r.partID = partID
		out = append(out, r)
		segStart = len(out)
		afterPrevCite = true
	}
	return out, partID
}

func leadingNonClaimOffset(s string, stripPunct bool) int {
	i := 0
	for i < len(s) {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == ' ' || r == '\t' {
			i += n
			continue
		}
		if stripPunct && isClaimLeadingPunct(r) {
			i += n
			continue
		}
		break
	}
	return i
}

func isClaimLeadingPunct(r rune) bool {
	switch r {
	case ',', '，', '.', '。', ';', '；', ':', '：', '!', '！', '?', '？', '、',
		')', '）', '」', '』', '”', '’', '"', '\'':
		return true
	}
	return false
}

// findLastSentenceBoundary returns the run index and byte offset right after the
// last sentence boundary (including trailing closing quotes and horizontal
// whitespace) within runs, or (-1, 0) if none exists.
func findLastSentenceBoundary(runs []qaRun) (int, int) {
	bestRun, bestByte := -1, 0
	for ri, r := range runs {
		if r.code || r.url != "" || r.wikiTarget != "" || r.math != "" || r.imageURL != "" || r.footnote != "" || len(r.cites) > 0 {
			continue
		}
		s := r.text
		for i := 0; i < len(s); {
			ch, n := utf8.DecodeRuneInString(s[i:])
			next := i + n
			switch ch {
			case '\n':
				cut := consumeHorizontalSpace(s, next)
				bestRun, bestByte = ri, cut
			case '。', '！', '？':
				cut := consumeClosingQuotesAndSpace(s, next)
				bestRun, bestByte = ri, cut
			case '.', '!', '?':
				followedBySpace := false
				if next < len(s) {
					nr, _ := utf8.DecodeRuneInString(s[next:])
					followedBySpace = nr == ' ' || nr == '\t' || nr == '\n'
				} else if ri+1 < len(runs) && len(runs[ri+1].text) > 0 {
					nr, _ := utf8.DecodeRuneInString(runs[ri+1].text)
					followedBySpace = nr == ' ' || nr == '\t' || nr == '\n'
				}
				if followedBySpace {
					cut := consumeClosingQuotesAndSpace(s, next)
					bestRun, bestByte = ri, cut
				}
			}
			i = next
		}
	}
	return bestRun, bestByte
}

func consumeHorizontalSpace(s string, pos int) int {
	for pos < len(s) {
		r, n := utf8.DecodeRuneInString(s[pos:])
		if r == ' ' || r == '\t' {
			pos += n
			continue
		}
		break
	}
	return pos
}

func consumeClosingQuotesAndSpace(s string, pos int) int {
	for pos < len(s) {
		r, n := utf8.DecodeRuneInString(s[pos:])
		if r == '”' || r == '’' || r == '」' || r == '』' || r == '"' || r == '\'' || r == ')' || r == '）' {
			pos += n
			continue
		}
		break
	}
	return consumeHorizontalSpace(s, pos)
}

func qaRunChars(r qaRun) int {
	if r.code {
		return 0
	} // upstream skips pre/code/svg/math
	if len(r.cites) > 0 || r.math != "" || r.imageURL != "" || r.footnote != "" {
		return 1
	}
	return utf8.RuneCountInString(r.text)
}

func qaAnimateBlocks(blocks []qaBlock, now time.Time, enabled bool, gap time.Duration, isOuterLast bool) {
	for i := range blocks {
		b := &blocks[i]
		count := 0
		for _, r := range b.runs {
			count += qaRunChars(r)
		}
		for _, cell := range b.cells {
			for _, r := range cell.runs {
				count += qaRunChars(r)
			}
		}
		b.fade.update(now, count, utf8.RuneCountInString(b.raw), isOuterLast && i == len(blocks)-1, enabled, gap)
		if len(b.children) > 0 {
			qaAnimateBlocks(b.children, now, enabled, gap, isOuterLast && i == len(blocks)-1)
		}
	}
}

func (v *qaTurnView) animate(now time.Time, enabled bool) {
	if v.animated && v.animatedSource == v.source && v.animationEnabled == enabled {
		return
	}
	v.animated, v.animatedSource, v.animationEnabled = true, v.source, enabled
	gap := now.Sub(v.revealAt)
	qaAnimateBlocks(v.blocks, now, enabled, gap, true)
	v.revealAt = now
}

// enrich resolves clean document titles, folder breadcrumbs, enclosing section
// headings and recalled plain-text excerpts once per answer revision.
func (v *qaTurnView) enrich(fs *spacefs.FS) {
	if v.enrichedFor == v.source && (len(v.refs) == 0 || len(v.byNum) == len(v.refs)) {
		return
	}
	v.enrichedFor = v.source
	v.byNum = make(map[int]citeRef, len(v.refs))

	for i := range v.refs {
		r := &v.refs[i]
		r.title = vault.Title(r.cite.Path)
		r.folder = docFolderBreadcrumb(r.cite.Path)
		r.section = ""
		r.excerpt = ""
		if fs != nil {
			if p, err := fs.Page(r.cite.Path); err == nil {
				if p.Title != "" {
					r.title = p.Title
				}
				loc := p.Describe(r.cite.From, r.cite.To)
				if loc.Section != "" && loc.Section != r.title {
					r.section = loc.Section
				}
				r.excerpt = loc.Excerpt
			}
		}
		v.byNum[r.n] = *r
	}
}
