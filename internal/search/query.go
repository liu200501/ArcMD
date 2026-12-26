package search

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/wiki"
)

// Match is one occurrence of a query inside a document's indexed text.
// Line is 1-based; Start and End are byte offsets into the indexed text.
type Match struct {
	Line  int
	Start int
	End   int
}

type queryKind uint8

const (
	qBare queryKind = iota
	qPhrase
	qRegex
)

type queryNode interface{ queryNode() }

type nodeAnd struct{ kids []queryNode }
type nodeOr struct{ kids []queryNode }
type nodeNot struct{ kid queryNode }
type nodeTerm struct {
	kind queryKind
	text string
	re   *regexp.Regexp
}
type nodeOp struct {
	op  string
	arg queryNode
}

func (*nodeAnd) queryNode()  {}
func (*nodeOr) queryNode()   {}
func (*nodeNot) queryNode()  {}
func (*nodeTerm) queryNode() {}
func (*nodeOp) queryNode()   {}

var queryOperators = map[string]bool{
	"file": true, "path": true, "content": true, "tag": true,
	"line": true, "block": true, "section": true,
	"task": true, "task-todo": true, "task-done": true,
}

type qTokenKind uint8

const (
	tokWord qTokenKind = iota
	tokPhrase
	tokRegex
	tokOp
	tokLParen
	tokRParen
	tokNot
	tokOr
)

type qToken struct {
	kind qTokenKind
	text string
}

func lexQuery(input string) ([]qToken, error) {
	var out []qToken
	rs := []rune(input)
	for i := 0; i < len(rs); {
		r := rs[i]
		if unicode.IsSpace(r) {
			i++
			continue
		}
		switch r {
		case '(':
			out = append(out, qToken{kind: tokLParen, text: "("})
			i++
			continue
		case ')':
			out = append(out, qToken{kind: tokRParen, text: ")"})
			i++
			continue
		case '-':
			out = append(out, qToken{kind: tokNot, text: "-"})
			i++
			continue
		case '"':
			j := i + 1
			var b strings.Builder
			closed := false
			for j < len(rs) {
				if rs[j] == '\\' && j+1 < len(rs) {
					b.WriteRune(rs[j+1])
					j += 2
					continue
				}
				if rs[j] == '"' {
					closed = true
					j++
					break
				}
				b.WriteRune(rs[j])
				j++
			}
			if !closed {
				return nil, fmt.Errorf("未闭合的引号")
			}
			out = append(out, qToken{kind: tokPhrase, text: b.String()})
			i = j
			continue
		case '/':
			j := i + 1
			var b strings.Builder
			closed := false
			for j < len(rs) {
				if rs[j] == '\\' && j+1 < len(rs) {
					b.WriteRune(rs[j])
					b.WriteRune(rs[j+1])
					j += 2
					continue
				}
				if rs[j] == '/' {
					closed = true
					j++
					break
				}
				b.WriteRune(rs[j])
				j++
			}
			if !closed {
				return nil, fmt.Errorf("未闭合的正则表达式")
			}
			out = append(out, qToken{kind: tokRegex, text: b.String()})
			i = j
			continue
		}
		// A word runs until whitespace, a parenthesis, or a known operator's
		// colon. Quotes and slashes inside words stay literal.
		j := i
		opName := ""
		for j < len(rs) {
			c := rs[j]
			if unicode.IsSpace(c) || c == '(' || c == ')' {
				break
			}
			if c == ':' && j > i {
				cand := strings.ToLower(string(rs[i:j]))
				if queryOperators[cand] {
					opName = cand
					break
				}
			}
			j++
		}
		if opName != "" {
			out = append(out, qToken{kind: tokOp, text: opName})
			i = j + 1
			continue
		}
		word := string(rs[i:j])
		if word == "OR" {
			out = append(out, qToken{kind: tokOr, text: word})
		} else {
			out = append(out, qToken{kind: tokWord, text: word})
		}
		i = j
	}
	return out, nil
}

type qParser struct {
	tokens []qToken
	pos    int
	opts   Opts
}

func (p *qParser) peek() (qToken, bool) {
	if p.pos >= len(p.tokens) {
		return qToken{}, false
	}
	return p.tokens[p.pos], true
}

func (p *qParser) next() qToken {
	t := p.tokens[p.pos]
	p.pos++
	return t
}

func compileTerm(kind queryKind, text string, opts Opts) (*nodeTerm, error) {
	pat := text
	switch kind {
	case qBare, qPhrase:
		pat = regexp.QuoteMeta(text)
	case qRegex:
		// The pattern is used as written; case-insensitivity is the default
		// gmi flag behavior unless the case-sensitive toggle is on.
	}
	// Obsidian's default flags are gmi: global matching, multiline anchors and
	// case-insensitive matching. The case-sensitive toggle drops only i.
	if !opts.CaseSensitive {
		pat = "(?im)" + pat
	} else {
		pat = "(?m)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return nil, fmt.Errorf("正则表达式无效：%v", err)
	}
	return &nodeTerm{kind: kind, text: text, re: re}, nil
}

func (p *qParser) parseExpr() (queryNode, error) {
	return p.parseOr()
}

func (p *qParser) parseOr() (queryNode, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	var kids []queryNode
	kids = append(kids, left)
	for {
		t, ok := p.peek()
		if !ok || t.kind != tokOr {
			break
		}
		p.next()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		kids = append(kids, right)
	}
	if len(kids) == 1 {
		return kids[0], nil
	}
	return &nodeOr{kids: kids}, nil
}

func (p *qParser) parseAnd() (queryNode, error) {
	var kids []queryNode
	for {
		t, ok := p.peek()
		if !ok || t.kind == tokOr || t.kind == tokRParen {
			break
		}
		kid, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		kids = append(kids, kid)
	}
	if len(kids) == 0 {
		return nil, fmt.Errorf("查询不完整")
	}
	if len(kids) == 1 {
		return kids[0], nil
	}
	return &nodeAnd{kids: kids}, nil
}

func (p *qParser) parseUnary() (queryNode, error) {
	t, ok := p.peek()
	if !ok {
		return nil, fmt.Errorf("查询不完整")
	}
	if t.kind == tokNot {
		p.next()
		kid, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &nodeNot{kid: kid}, nil
	}
	return p.parsePrimary()
}

func (p *qParser) parsePrimary() (queryNode, error) {
	t, ok := p.peek()
	if !ok {
		return nil, fmt.Errorf("查询不完整")
	}
	p.next()
	switch t.kind {
	case tokLParen:
		kid, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if n, ok := p.peek(); !ok || n.kind != tokRParen {
			return nil, fmt.Errorf("缺少右括号")
		}
		p.next()
		return kid, nil
	case tokRParen:
		return nil, fmt.Errorf("多余的右括号")
	case tokWord, tokPhrase, tokRegex:
		kind := qBare
		if t.kind == tokPhrase {
			kind = qPhrase
		} else if t.kind == tokRegex {
			kind = qRegex
		}
		return compileTerm(kind, t.text, p.opts)
	case tokOp:
		return p.parseOperator(t.text)
	default:
		return nil, fmt.Errorf("意外的查询符号 %q", t.text)
	}
}

func (p *qParser) parseOperator(op string) (queryNode, error) {
	next, ok := p.peek()
	if !ok || next.kind == tokOr || next.kind == tokRParen {
		// A bare operator like "task:" filters on the operator alone.
		return &nodeOp{op: op}, nil
	}
	arg, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	return &nodeOp{op: op, arg: arg}, nil
}

// ParseQuery parses an Obsidian-style search query.
func ParseQuery(query string, opts Opts) (queryNode, error) {
	tokens, err := lexQuery(query)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, fmt.Errorf("查询为空")
	}
	p := &qParser{tokens: tokens, opts: opts}
	n, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.tokens) {
		return nil, fmt.Errorf("查询中有多余内容")
	}
	return n, nil
}

// needsText reports whether evaluating n requires document body text.
// file: and path: queries are answered from path metadata alone; tag: only
// needs cached tags for filtering (positions are read for candidates later).
func needsText(n queryNode) bool {
	switch t := n.(type) {
	case *nodeAnd:
		for _, k := range t.kids {
			if needsText(k) {
				return true
			}
		}
		return false
	case *nodeOr:
		for _, k := range t.kids {
			if needsText(k) {
				return true
			}
		}
		return false
	case *nodeNot:
		return needsText(t.kid)
	case *nodeTerm:
		return true
	case *nodeOp:
		if t.op == "file" || t.op == "path" || t.op == "tag" {
			return false
		}
		return true
	}
	return true
}

func hasTagOperator(n queryNode) bool {
	switch t := n.(type) {
	case *nodeAnd:
		for _, k := range t.kids {
			if hasTagOperator(k) {
				return true
			}
		}
	case *nodeOr:
		for _, k := range t.kids {
			if hasTagOperator(k) {
				return true
			}
		}
	case *nodeNot:
		return hasTagOperator(t.kid)
	case *nodeOp:
		return t.op == "tag"
	}
	return false
}

// positiveTags collects tag filters that must hold for an AND branch, so
// cached tags can prune candidates before reading document text.
func positiveTags(n queryNode) []string {
	var out []string
	var walk func(queryNode)
	walk = func(node queryNode) {
		switch t := node.(type) {
		case *nodeAnd:
			for _, k := range t.kids {
				walk(k)
			}
		case *nodeOp:
			if t.op != "tag" {
				return
			}
			for _, lit := range literalTerms(t.arg) {
				tag := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(lit.text), "#"))
				if tag != "" {
					out = append(out, tag)
				}
			}
		}
	}
	walk(n)
	return out
}

func literalTerms(n queryNode) []*nodeTerm {
	var out []*nodeTerm
	var walk func(queryNode)
	walk = func(node queryNode) {
		switch t := node.(type) {
		case *nodeTerm:
			out = append(out, t)
		case *nodeAnd:
			for _, k := range t.kids {
				walk(k)
			}
		case *nodeOr:
			for _, k := range t.kids {
				walk(k)
			}
		case *nodeNot:
			walk(t.kid)
		case *nodeOp:
			if t.op == "content" {
				walk(t.arg)
			}
		}
	}
	if n != nil {
		walk(n)
	}
	return out
}

type docScope struct {
	start, end int
	line       int
}

type taskScope struct {
	docScope
	done bool
}

type queryDoc struct {
	space, rel, fileName, filePath string
	text                           string
	codeSpans                      [][2]int
	cachedTags                     []string
	hasCachedTags                  bool
	opts                           Opts
	lineStarts                     []int
	blocks                         []docScope
	sections                       []docScope
	tasks                          []taskScope
	tagHits                        []tagHit
	tagHitsReady                   bool
}

type tagHit struct {
	name       string
	start, end int
}

func (d *queryDoc) build() {
	d.lineStarts = []int{0}
	for i := 0; i < len(d.text); i++ {
		if d.text[i] == '\n' {
			d.lineStarts = append(d.lineStarts, i+1)
		}
	}
	d.blocks = buildBlocks(d.text)
	d.sections = buildSections(d.text)
	d.tasks = buildTasks(d.text)
}

func (d *queryDoc) lineAt(byteOff int) int {
	i := sort.Search(len(d.lineStarts), func(i int) bool { return d.lineStarts[i] > byteOff }) - 1
	if i < 0 {
		i = 0
	}
	return i + 1
}

func (d *queryDoc) fullScope() docScope {
	return docScope{start: 0, end: len(d.text), line: 1}
}

func buildBlocks(text string) []docScope {
	var out []docScope
	lineStart := 0
	blockStart := -1
	lineNo := 0
	inFence := false
	fenceChar := byte(0)
	flush := func(end int) {
		if blockStart >= 0 && end > blockStart {
			out = append(out, docScope{start: blockStart, end: end, line: lineNoAt(text, blockStart)})
		}
		blockStart = -1
	}
	for lineStart <= len(text) {
		lineEnd := strings.IndexByte(text[lineStart:], '\n')
		next := len(text) + 1
		if lineEnd < 0 {
			lineEnd = len(text)
		} else {
			lineEnd += lineStart
			next = lineEnd + 1
		}
		lineNo++
		line := text[lineStart:lineEnd]
		trimmed := strings.TrimSpace(line)
		if inFence {
			if isFence(trimmed) && (trimmed == "" || trimmed[0] == fenceChar) {
				inFence = false
			}
			lineStart = next
			continue
		}
		if isFence(trimmed) {
			flush(lineStart)
			blockStart = lineStart
			inFence = true
			fenceChar = trimmed[0]
			lineStart = next
			continue
		}
		if trimmed == "" {
			flush(lineStart)
			lineStart = next
			continue
		}
		if isHeadingLine(line) || isListItemLine(line) {
			flush(lineStart)
			blockStart = lineStart
		} else if blockStart < 0 {
			blockStart = lineStart
		}
		if lineEnd >= len(text) {
			flush(len(text))
		}
		lineStart = next
	}
	flush(len(text))
	return out
}

func lineNoAt(text string, off int) int {
	if off < 0 {
		off = 0
	}
	if off > len(text) {
		off = len(text)
	}
	return 1 + strings.Count(text[:off], "\n")
}

func isFence(trimmed string) bool {
	return strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")
}

func isHeadingLine(line string) bool {
	t := strings.TrimLeft(line, " ")
	if len(line)-len(t) > 3 || !strings.HasPrefix(t, "#") {
		return false
	}
	n := 0
	for n < len(t) && t[n] == '#' {
		n++
	}
	return n >= 1 && n <= 6 && (n == len(t) || t[n] == ' ' || t[n] == '\t')
}

func headingLevel(line string) int {
	t := strings.TrimLeft(line, " ")
	n := 0
	for n < len(t) && t[n] == '#' {
		n++
	}
	return n
}

func isListItemLine(line string) bool {
	t := strings.TrimLeft(line, " \t")
	if strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") || strings.HasPrefix(t, "+ ") {
		return true
	}
	i := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
	}
	return i > 0 && i < len(t) && (t[i] == '.' || t[i] == ')') && i+1 < len(t) && t[i+1] == ' '
}

func buildSections(text string) []docScope {
	type heading struct {
		lineNo, level, start int
	}
	var headings []heading
	lineStart := 0
	lineNo := 0
	inFence := false
	var fenceChar byte
	for lineStart <= len(text) {
		lineEnd := strings.IndexByte(text[lineStart:], '\n')
		next := len(text) + 1
		if lineEnd < 0 {
			lineEnd = len(text)
		} else {
			lineEnd += lineStart
			next = lineEnd + 1
		}
		lineNo++
		line := text[lineStart:lineEnd]
		trimmed := strings.TrimSpace(line)
		if inFence {
			if isFence(trimmed) && trimmed[0] == fenceChar {
				inFence = false
			}
			lineStart = next
			continue
		}
		if isFence(trimmed) {
			inFence = true
			fenceChar = trimmed[0]
			lineStart = next
			continue
		}
		if isHeadingLine(line) {
			headings = append(headings, heading{lineNo: lineNo, level: headingLevel(line), start: lineStart})
		}
		lineStart = next
	}
	var out []docScope
	if len(headings) == 0 {
		if len(text) > 0 {
			out = append(out, docScope{start: 0, end: len(text), line: 1})
		}
		return out
	}
	if headings[0].start > 0 {
		out = append(out, docScope{start: 0, end: headings[0].start, line: 1})
	}
	for i, h := range headings {
		end := len(text)
		for j := i + 1; j < len(headings); j++ {
			if headings[j].level <= h.level {
				end = headings[j].start
				break
			}
		}
		out = append(out, docScope{start: h.start, end: end, line: h.lineNo})
	}
	return out
}

func buildTasks(text string) []taskScope {
	var out []taskScope
	lineStart := 0
	lineNo := 0
	for lineStart <= len(text) {
		lineEnd := strings.IndexByte(text[lineStart:], '\n')
		next := len(text) + 1
		if lineEnd < 0 {
			lineEnd = len(text)
		} else {
			lineEnd += lineStart
			next = lineEnd + 1
		}
		lineNo++
		line := text[lineStart:lineEnd]
		t := strings.TrimLeft(line, " \t")
		// Optional bullet or ordered marker.
		if strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") || strings.HasPrefix(t, "+ ") {
			t = t[2:]
		} else {
			i := 0
			for i < len(t) && t[i] >= '0' && t[i] <= '9' {
				i++
			}
			if i > 0 && i+1 < len(t) && (t[i] == '.' || t[i] == ')') && t[i+1] == ' ' {
				t = t[i+2:]
			}
		}
		if len(t) >= 3 && t[0] == '[' && t[2] == ']' && (t[1] == ' ' || t[1] == 'x' || t[1] == 'X') {
			out = append(out, taskScope{
				docScope: docScope{start: lineStart, end: lineEnd, line: lineNo},
				done:     t[1] == 'x' || t[1] == 'X',
			})
		}
		lineStart = next
	}
	return out
}

// markdownCodeSpans finds fenced code blocks and inline code so #tags inside
// code are ignored when a query runs on raw Markdown source.
func markdownCodeSpans(text string) [][2]int {
	var spans [][2]int
	lineStart := 0
	inFence := false
	fenceStart := 0
	var fenceChar byte
	for lineStart <= len(text) {
		lineEnd := strings.IndexByte(text[lineStart:], '\n')
		next := len(text) + 1
		if lineEnd < 0 {
			lineEnd = len(text)
		} else {
			lineEnd += lineStart
			next = lineEnd + 1
		}
		line := text[lineStart:lineEnd]
		trimmed := strings.TrimSpace(line)
		if inFence {
			if isFence(trimmed) && trimmed[0] == fenceChar {
				spans = append(spans, [2]int{fenceStart, lineEnd})
				inFence = false
			}
		} else if isFence(trimmed) {
			inFence = true
			fenceChar = trimmed[0]
			fenceStart = lineStart
		} else {
			for i := 0; i < len(line); i++ {
				if line[i] != '`' {
					continue
				}
				j := strings.IndexByte(line[i+1:], '`')
				if j < 0 {
					break
				}
				end := lineStart + i + 1 + j + 1
				spans = append(spans, [2]int{lineStart + i, end})
				i += 1 + j
			}
		}
		lineStart = next
	}
	if inFence {
		spans = append(spans, [2]int{fenceStart, len(text)})
	}
	return spans
}

func wordBoundaryOK(text string, start, end int) bool {
	if start > 0 {
		if r, _ := utf8.DecodeLastRuneInString(text[:start]); isWordRune(r) {
			return false
		}
	}
	if end < len(text) {
		if r, _ := utf8.DecodeRuneInString(text[end:]); isWordRune(r) {
			return false
		}
	}
	return true
}

func (d *queryDoc) termHits(t *nodeTerm, sc docScope, wordBoundary bool) []textMatch {
	if t == nil || t.re == nil || sc.start >= sc.end || sc.start < 0 || sc.end > len(d.text) {
		return nil
	}
	slice := d.text[sc.start:sc.end]
	locs := t.re.FindAllStringIndex(slice, -1)
	var out []textMatch
	for _, loc := range locs {
		if loc[0] == loc[1] {
			continue
		}
		absStart, absEnd := sc.start+loc[0], sc.start+loc[1]
		if wordBoundary && !wordBoundaryOK(d.text, absStart, absEnd) {
			continue
		}
		out = append(out, textMatch{line: d.lineAt(absStart), start: absStart, end: absEnd})
	}
	return out
}

type textMatch struct {
	line       int
	start, end int
}

func mergeMatches(a, b []textMatch) []textMatch {
	out := append(a, b...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].start != out[j].start {
			return out[i].start < out[j].start
		}
		return out[i].end < out[j].end
	})
	// Deduplicate identical ranges.
	n := 0
	for _, m := range out {
		if n > 0 && out[n-1].start == m.start && out[n-1].end == m.end {
			continue
		}
		out[n] = m
		n++
	}
	return out[:n]
}

func (d *queryDoc) eval(n queryNode, sc docScope) (bool, []textMatch) {
	switch t := n.(type) {
	case *nodeAnd:
		var hits []textMatch
		for _, k := range t.kids {
			ok, h := d.eval(k, sc)
			if !ok {
				return false, nil
			}
			hits = mergeMatches(hits, h)
		}
		return true, hits
	case *nodeOr:
		var hits []textMatch
		any := false
		for _, k := range t.kids {
			ok, h := d.eval(k, sc)
			if ok {
				any = true
				hits = mergeMatches(hits, h)
			}
		}
		return any, hits
	case *nodeNot:
		ok, _ := d.eval(t.kid, sc)
		return !ok, nil
	case *nodeTerm:
		wordBoundary := t.kind == qPhrase || d.opts.WholeWord
		hits := d.termHits(t, sc, wordBoundary)
		return len(hits) > 0, hits
	case *nodeOp:
		return d.evalOp(t, sc)
	}
	return false, nil
}

func (d *queryDoc) evalOp(op *nodeOp, sc docScope) (bool, []textMatch) {
	switch op.op {
	case "file", "path":
		target := d.fileName
		if op.op == "path" {
			target = d.filePath
		}
		if op.arg == nil {
			return target != "", nil
		}
		ok := matchMetaNode(op.arg, target)
		if !ok {
			return false, nil
		}
		return true, []textMatch{{line: 1, start: 0, end: 0}}
	case "content":
		if op.arg == nil {
			return false, nil
		}
		return d.eval(op.arg, sc)
	case "tag":
		if op.arg == nil {
			return len(d.allTagHits()) > 0, d.tagMatchesIn(op.arg, sc)
		}
		hits := d.tagMatchesIn(op.arg, sc)
		return len(hits) > 0, hits
	case "line":
		if op.arg == nil {
			return false, nil
		}
		var out []textMatch
		any := false
		lineStart := 0
		for lineStart <= len(d.text) {
			lineEnd := strings.IndexByte(d.text[lineStart:], '\n')
			next := len(d.text) + 1
			if lineEnd < 0 {
				lineEnd = len(d.text)
			} else {
				lineEnd += lineStart
				next = lineEnd + 1
			}
			sub := docScope{start: lineStart, end: lineEnd, line: d.lineAt(lineStart)}
			if sub.start >= sc.start && sub.end <= sc.end {
				if ok, h := d.eval(op.arg, sub); ok {
					any = true
					out = mergeMatches(out, h)
				}
			}
			lineStart = next
		}
		return any, out
	case "block":
		if op.arg == nil {
			return false, nil
		}
		var out []textMatch
		any := false
		for _, blk := range d.blocks {
			if blk.start < sc.start || blk.end > sc.end {
				continue
			}
			if ok, h := d.eval(op.arg, blk); ok {
				any = true
				out = mergeMatches(out, h)
			}
		}
		return any, out
	case "section":
		if op.arg == nil {
			return false, nil
		}
		var out []textMatch
		any := false
		for _, sec := range d.sections {
			if sec.start < sc.start || sec.end > sc.end {
				continue
			}
			if ok, h := d.eval(op.arg, sec); ok {
				any = true
				out = mergeMatches(out, h)
			}
		}
		return any, out
	case "task", "task-todo", "task-done":
		var out []textMatch
		any := false
		for _, task := range d.tasks {
			if task.start < sc.start || task.end > sc.end {
				continue
			}
			if op.op == "task-todo" && task.done {
				continue
			}
			if op.op == "task-done" && !task.done {
				continue
			}
			if op.arg == nil {
				any = true
				out = mergeMatches(out, []textMatch{{line: task.line, start: task.start, end: task.start}})
				continue
			}
			if ok, h := d.eval(op.arg, task.docScope); ok {
				any = true
				if len(h) == 0 {
					h = []textMatch{{line: task.line, start: task.start, end: task.start}}
				}
				out = mergeMatches(out, h)
			}
		}
		return any, out
	}
	return false, nil
}

func (d *queryDoc) allTagHits() []tagHit {
	if d.tagHitsReady {
		return d.tagHits
	}
	d.tagHitsReady = true
	if !strings.Contains(d.text, "#") {
		return nil
	}
	for _, t := range wiki.TagsExcluding(d.text, d.codeSpans) {
		d.tagHits = append(d.tagHits, tagHit{name: strings.ToLower(t.Name), start: t.Start, end: t.End})
	}
	return d.tagHits
}

func tagNameMatches(name, want string) bool {
	return name == want || strings.HasPrefix(name, want+"/")
}

func (d *queryDoc) tagMatchesIn(arg queryNode, sc docScope) []textMatch {
	if arg == nil {
		return nil
	}
	terms := literalTerms(arg)
	var out []textMatch
	for _, t := range terms {
		want := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(t.text), "#"))
		if want == "" {
			continue
		}
		for _, th := range d.allTagHits() {
			if !tagNameMatches(th.name, want) {
				continue
			}
			if th.start < sc.start || th.end > sc.end {
				continue
			}
			out = mergeMatches(out, []textMatch{{line: d.lineAt(th.start), start: th.start, end: th.end}})
		}
	}
	return out
}

// matchMetaNode evaluates a file:/path: argument against a name or path.
func matchMetaNode(n queryNode, target string) bool {
	switch t := n.(type) {
	case *nodeTerm:
		return t.re != nil && t.re.MatchString(target)
	case *nodeAnd:
		for _, k := range t.kids {
			if !matchMetaNode(k, target) {
				return false
			}
		}
		return len(t.kids) > 0
	case *nodeOr:
		for _, k := range t.kids {
			if matchMetaNode(k, target) {
				return true
			}
		}
		return false
	case *nodeNot:
		return !matchMetaNode(t.kid, target)
	case *nodeOp:
		if t.op == "content" {
			return matchMetaNode(t.arg, target)
		}
	}
	return false
}

func metaTagNames(n queryNode) []string {
	var out []string
	for _, lit := range literalTerms(n) {
		tag := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(lit.text), "#"))
		if tag != "" {
			out = append(out, tag)
		}
	}
	return out
}

// Query evaluates an Obsidian-style query against the index. It returns hits
// in the index's order, documents with more matches first. A parse error is
// returned instead of silently falling back to a literal search.
func (ix *Index) Query(query string, live *Live, limit int, opts Opts) ([]Hit, error) {
	q := strings.TrimSpace(query)
	if q == "" || limit <= 0 {
		return nil, nil
	}
	ast, err := ParseQuery(q, opts)
	if err != nil {
		return nil, err
	}
	contentNeeded := needsText(ast)
	tagFilter := positiveTags(ast)

	var hits []Hit
	visit := func(space, rel, text string, codeSpans [][2]int, tags []string, tagsReady bool, hadText bool) {
		d := &queryDoc{
			space: space, rel: rel,
			fileName: path.Base(rel), filePath: rel,
			text: text, codeSpans: codeSpans,
			cachedTags: tags, hasCachedTags: tagsReady,
			opts: opts,
		}
		d.build()
		// Metadata prefilter for tag filters.
		if len(tagFilter) > 0 {
			if tagsReady {
				for _, want := range tagFilter {
					if !tagsContain(d.cachedTags, want) {
						return
					}
				}
			}
		}
		if !contentNeeded {
			// Answer metadata-only queries without reading body text.
			ok := evalMetaOnly(d, ast)
			if !ok {
				return
			}
			if hasTagOperator(ast) && !hadText {
				// A tag position needs the text; callers that only filter
				// with metadata still get a valid synthetic hit.
				hits = append(hits, Hit{Space: space, Path: rel, Count: 1, Snippet: rel, Term: q})
				return
			}
		}
		ok, ms := d.eval(ast, d.fullScope())
		if !ok {
			return
		}
		hit := Hit{Space: space, Path: rel, Count: len(ms)}
		if hit.Count == 0 {
			hit.Count = 1
		}
		for _, m := range ms {
			hit.Matches = append(hit.Matches, Match{Line: m.line, Start: m.start, End: m.end})
			if len(hit.Matches) >= 200 {
				break
			}
		}
		if len(ms) > 0 && len(text) > 0 {
			m := ms[0]
			runePos := utf8.RuneCountInString(text[:min(max(m.start, 0), len(text))])
			runeLen := utf8.RuneCountInString(text[min(max(m.start, 0), len(text)):min(max(m.end, 0), len(text))])
			if runeLen == 0 {
				runeLen = 1
			}
			hit.Snippet, hit.Match = snip(text, runePos, runeLen)
		} else {
			hit.Snippet = rel
			hit.Match = [2]int{0, len(rel)}
		}
		if len(ms) > 0 && len(text) > 0 {
			s, e := min(max(ms[0].start, 0), len(text)), min(max(ms[0].end, 0), len(text))
			if e > s {
				hit.Term = text[s:e]
			} else {
				hit.Term = q
			}
		} else {
			hit.Term = q
		}
		hits = append(hits, hit)
	}

	if ix != nil {
		var cr *cacheReader
		defer func() { cr.close() }()
		seenLive := false
		markdownRaw := func(e *entry) (string, [][2]int, bool) {
			if e == nil || !vault.IsMarkdown(e.path) || e.file == "" {
				return "", nil, false
			}
			raw, err := os.ReadFile(e.file)
			if err != nil {
				return "", nil, false
			}
			txt := string(raw)
			return txt, markdownCodeSpans(txt), true
		}
		handleStr := func(space, rel, text string, codeSpans [][2]int, tags []string, tagsReady bool) {
			visit(space, rel, text, codeSpans, tags, tagsReady, true)
		}
		handleEntry := func(e *entry) {
			if live != nil && live.Space == e.space && live.Path == e.path {
				seenLive = true
				handleStr(e.space, e.path, live.Text, live.CodeSpans, nil, false)
				return
			}
			if over, ok := ix.overlay[key{e.space, e.path}]; ok {
				handleStr(e.space, e.path, over.text, over.codeSpans, nil, false)
				return
			}
			if !contentNeeded {
				if hasTagOperator(ast) {
					// Cached tags can filter candidates; candidate text is
					// read only to compute the tag positions.
					if e.metaReady {
						tags := e.tags
						if len(tagFilter) > 0 {
							for _, want := range tagFilter {
								if !tagsContain(tags, want) {
									return
								}
							}
						}
					}
					if raw, spans, ok := markdownRaw(e); ok {
						visit(e.space, e.path, raw, spans, e.tags, e.metaReady, true)
						return
					}
					if e.diskBacked {
						if cr == nil {
							cr = openCacheReader(ix.cachePath, ix.cacheGen)
						}
						if txt, ok := cr.readString(e.textOff, e.textLen); ok {
							visit(e.space, e.path, txt, e.codeSpans, e.tags, e.metaReady, true)
						}
					} else {
						visit(e.space, e.path, e.text, e.codeSpans, e.tags, e.metaReady, true)
					}
					return
				}
				visit(e.space, e.path, "", nil, e.tags, e.metaReady, false)
				return
			}
			if len(tagFilter) > 0 && e.metaReady {
				for _, want := range tagFilter {
					if !tagsContain(e.tags, want) {
						return
					}
				}
			}
			if raw, spans, ok := markdownRaw(e); ok {
				handleStr(e.space, e.path, raw, spans, e.tags, e.metaReady)
				return
			}
			if e.diskBacked {
				if e.textLen == 0 {
					return
				}
				if cr == nil {
					cr = openCacheReader(ix.cachePath, ix.cacheGen)
				}
				if txt, ok := cr.readString(e.textOff, e.textLen); ok {
					handleStr(e.space, e.path, txt, e.codeSpans, e.tags, e.metaReady)
				}
				return
			}
			handleStr(e.space, e.path, e.text, e.codeSpans, e.tags, e.metaReady)
		}
		for _, k := range ix.order {
			if e := ix.entries[k]; e != nil {
				handleEntry(e)
			}
		}
		for _, k := range ix.extra {
			if live != nil && live.Space == k.space && live.Path == k.path {
				seenLive = true
				handleStr(k.space, k.path, live.Text, live.CodeSpans, nil, false)
				continue
			}
			over := ix.overlay[k]
			handleStr(k.space, k.path, over.text, over.codeSpans, nil, false)
		}
		if live != nil && !seenLive {
			handleStr(live.Space, live.Path, live.Text, live.CodeSpans, nil, false)
		}
	} else if live != nil {
		visit(live.Space, live.Path, live.Text, live.CodeSpans, nil, false, true)
	}

	slices.SortStableFunc(hits, func(a, b Hit) int { return b.Count - a.Count })
	if len(hits) > limit {
		return slices.Clone(hits[:limit]), nil
	}
	return hits, nil
}

func tagsContain(tags []string, want string) bool {
	for _, t := range tags {
		if tagNameMatches(strings.ToLower(t), want) {
			return true
		}
	}
	return false
}

// evalMetaOnly evaluates a query that only uses file:/path:/tag: operators.
func evalMetaOnly(d *queryDoc, n queryNode) bool {
	switch t := n.(type) {
	case *nodeAnd:
		for _, k := range t.kids {
			if !evalMetaOnly(d, k) {
				return false
			}
		}
		return len(t.kids) > 0
	case *nodeOr:
		for _, k := range t.kids {
			if evalMetaOnly(d, k) {
				return true
			}
		}
		return false
	case *nodeNot:
		return !evalMetaOnly(d, t.kid)
	case *nodeOp:
		switch t.op {
		case "file":
			if t.arg == nil {
				return d.fileName != ""
			}
			return matchMetaNode(t.arg, d.fileName)
		case "path":
			if t.arg == nil {
				return d.filePath != ""
			}
			return matchMetaNode(t.arg, d.filePath)
		case "tag":
			tags := d.cachedTags
			if !d.hasCachedTags {
				tags = nil
				for _, th := range d.allTagHits() {
					tags = append(tags, th.name)
				}
			}
			if t.arg == nil {
				return len(tags) > 0
			}
			for _, want := range metaTagNames(t.arg) {
				if !tagsContain(tags, want) {
					return false
				}
			}
			return true
		}
		return false
	case *nodeTerm:
		return false
	}
	return false
}
