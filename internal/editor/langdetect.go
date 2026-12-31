package editor

import (
	"encoding/json"
	"regexp"
	"strings"
)

// codeLanguageSignals lists the shapes that betray a language in a code
// block. Each matching pattern adds one point; the language with the most
// points (and at least two) wins, so a single stray word never decides.
var codeLanguageSignals = []struct {
	lang  string
	pats  []string
	extra int
}{
	{"go", []string{
		`(?m)^\s*package\s+[a-z]\w*`,
		`\bfunc\s+(\(\w+\s+\*?\w+\)\s*)?\w+\s*\(`,
		`:=`,
		`\bfmt\.\w+`,
		`\bdefer\s`,
		`\bgo\s+func\b`,
		`\btype\s+\w+\s+(struct|interface)\b`,
		`\bchan\s`,
		`\brange\s+\w+`,
	}, 0},
	{"python", []string{
		`(?m)^\s*def\s+\w+\s*\(.*\)\s*:`,
		`(?m)^\s*class\s+\w+.*:\s*$`,
		`(?m)^\s*(from\s+[\w.]+\s+)?import\s+[\w.]+`,
		`\bself\.`,
		`\bprint\s*\(`,
		`\belif\b`,
		`(?m)^\s*for\s+\w+(\s*,\s*\w+)?\s+in\s+.*:`,
		`\b(None|True|False)\b`,
	}, 0},
	{"typescript", []string{
		`:\s*(string|number|boolean|any|void|unknown)\b`,
		`\binterface\s+\w+\s*\{`,
		`\btype\s+\w+\s*=`,
		`\benum\s+\w+`,
		`\bas\s+(const|string|number)\b`,
		`\bimport\s+type\b`,
	}, 0},
	{"javascript", []string{
		`\bfunction\s+\w*\s*\(`,
		`\bconsole\.log\s*\(`,
		`\b(const|let|var)\s+\w+\s*=`,
		`=>`,
		`\brequire\s*\(`,
		`\bmodule\.exports\b`,
		`\bdocument\.`,
		`\bJSON\.(parse|stringify)\b`,
	}, 0},
	{"rust", []string{
		`\bfn\s+\w+\s*\(`,
		`\blet\s+mut\b`,
		`\bprintln!\s*\(`,
		`\bimpl\b`,
		`\buse\s+\w+::`,
		`\bSome\(`,
		`\bResult<`,
		`\bpub\s+(fn|struct|enum)\b`,
	}, 0},
	{"csharp", []string{
		`\busing\s+System\b`,
		`\bnamespace\s+\w+`,
		`\bConsole\.WriteLine\s*\(`,
		`\bpublic\s+(static\s+)?(void|class|int|string)\b`,
		`\bnew\s+\w+\s*\(`,
		`\bget;\s*set;\b`,
	}, 0},
	{"java", []string{
		`\bpublic\s+static\s+void\s+main\b`,
		`\bSystem\.out\.print`,
		`\bimport\s+java\.`,
		`\bpublic\s+class\s+\w+`,
		`\bprivate\s+(final\s+)?\w+\s+\w+;`,
	}, 0},
	{"cpp", []string{
		`\bstd::`,
		`\busing\s+namespace\s+std\b`,
		`#include\s*<(iostream|vector|string|map|algorithm)>`,
		`\btemplate\s*<`,
		`\bclass\s+\w+\s*\{`,
		`\bcout\s*<<`,
		`\bnullptr\b`,
	}, 0},
	{"c", []string{
		`#include\s*<\w+\.h>`,
		`\bint\s+main\s*\(`,
		`\bprintf\s*\(`,
		`\bstruct\s+\w+\s*\{`,
		`\bvoid\s+\w+\s*\(`,
		`\bsizeof\b`,
	}, 0},
	{"kotlin", []string{
		`\bfun\s+\w+\s*\(`,
		`\bval\s+\w+\s*=`,
		`\bvar\s+\w+\s*:`,
		`\bdata\s+class\b`,
	}, 0},
	{"swift", []string{
		`\bimport\s+(Foundation|SwiftUI|UIKit)\b`,
		`\bfunc\s+\w+\s*\(`,
		`\bguard\s+let\b`,
		`\bvar\s+\w+\s*:`,
	}, 0},
	{"php", []string{
		`<\?php`,
		`\$\w+\s*=`,
		`\becho\s`,
	}, 0},
	{"ruby", []string{
		`(?m)^\s*def\s+\w+`,
		`(?m)^\s*end\s*$`,
		`\bputs\s`,
		`\brequire\s+['"]`,
	}, 0},
	{"lua", []string{
		`\blocal\s+\w+\s*=`,
		`\bfunction\s+\w+\s*\(`,
		`(?m)\bthen\s*$`,
		`(?m)^\s*end\s*$`,
	}, 0},
	{"powershell", []string{
		`\bGet-\w+`,
		`\bSet-\w+`,
		`\$env:`,
		`\bWrite-Host\b`,
		`\bparam\s*\(`,
		`\bforeach\s*\(`,
	}, 0},
	{"bash", []string{
		`\becho\s+["'$-]`,
		`\bif\s+\[\s`,
		`(?m)^\s*fi\s*$`,
		`\$\{?\w+\}?`,
		`\bexport\s+\w+=`,
		`\bfor\s+\w+\s+in\b`,
	}, 0},
	{"sql", []string{
		`(?i)\bselect\b.*\bfrom\b`,
		`(?i)\binsert\s+into\b`,
		`(?i)\bcreate\s+table\b`,
		`(?i)\bupdate\s+\w+\s+set\b`,
		`(?i)\border\s+by\b`,
		`(?i)\bgroup\s+by\b`,
	}, 0},
	{"yaml", []string{
		`(?m)^\s*[\w.-]+:\s`,
		`(?m)^\s*-\s+\w`,
		`(?m)^\s*---\s*$`,
		`(?m)^\s*[\w.-]+:\s*$`,
	}, 0},
	{"html", []string{
		`(?i)<!doctype\s+html`,
		`(?i)<html[\s>]`,
		`(?i)<(div|span|body|head|script|link|meta|h1|p)[\s>]`,
		`(?i)</(div|span|body|html|p)>`,
	}, 0},
	{"css", []string{
		`(?m)^\s*[\w.#:\[\]-]+\s*\{`,
		`(?m)^\s*[\w-]+\s*:\s*[^;]+;`,
		`@media\b`,
		`var\(--`,
	}, 0},
	{"xml", []string{
		`^\s*<\?xml`,
		`(?i)<[\w:-]+(\s[^>]*)?>.*</[\w:-]+>`,
	}, 0},
	{"dockerfile", []string{
		`(?im)^\s*FROM\s+\S+`,
		`(?m)^\s*RUN\s+`,
		`(?m)^\s*COPY\s+`,
	}, 0},
	{"markdown", []string{
		`(?m)^#{1,6}\s+\S`,
		`(?m)^\s*[-*+]\s+\S`,
		`\[[^\]]+\]\([^)]+\)`,
		"```",
	}, 0},
}

var codeLanguageRegexps = func() [][]*regexp.Regexp {
	out := make([][]*regexp.Regexp, len(codeLanguageSignals))
	for i, sig := range codeLanguageSignals {
		out[i] = make([]*regexp.Regexp, len(sig.pats))
		for j, p := range sig.pats {
			out[i][j] = regexp.MustCompile(p)
		}
	}
	return out
}()

// guessCodeLanguage names the language a code block's text most looks like,
// or "" when nothing stands out. It only looks at the text, never at a file
// name or a fence, so a pasted snippet can be recognised on its own.
func guessCodeLanguage(text string) string {
	s := strings.TrimSpace(text)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	first := s
	if i := strings.IndexAny(first, "\r\n"); i >= 0 {
		first = first[:i]
	}
	if strings.HasPrefix(s, "#!") {
		switch {
		case strings.Contains(lower, "python"):
			return "python"
		case strings.Contains(lower, "node"):
			return "javascript"
		case strings.Contains(lower, "pwsh"), strings.Contains(lower, "powershell"):
			return "powershell"
		case strings.Contains(first, "bash"), strings.Contains(first, "zsh"), strings.Contains(first, "/sh"):
			return "bash"
		}
	}
	if strings.HasPrefix(s, "<?php") {
		return "php"
	}
	if strings.HasPrefix(strings.ToLower(s), "<!doctype html") {
		return "html"
	}
	if strings.HasPrefix(strings.ToLower(s), "<?xml") {
		return "xml"
	}
	if (strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[")) && json.Valid([]byte(s)) {
		return "json"
	}
	best, bestScore := "", 0
	for i, sig := range codeLanguageSignals {
		score := sig.extra
		for _, re := range codeLanguageRegexps[i] {
			if re.MatchString(s) {
				score++
			}
		}
		if score > bestScore {
			best, bestScore = sig.lang, score
		}
	}
	if bestScore < 2 {
		return ""
	}
	return best
}

// autoDetectCodeLanguage detects a code block's language from its current
// text. It only replaces a language that was itself detected automatically;
// one picked by hand is never overwritten. Detection runs again after a large
// replacement (select-all paste, replacing a snippet), so JSON replaced by
// Python becomes python instead of keeping the old empty-only result.
func (e *Editor) autoDetectCodeLanguage(id string) {
	e.detectCodeLanguage(id, false)
}

// autoDetectCodeLanguageForce re-detects after a whole-snippet paste or
// replacement, replacing even a language picked by hand or inherited from an
// earlier paste.
func (e *Editor) autoDetectCodeLanguageForce(id string) {
	e.detectCodeLanguage(id, true)
}

func (e *Editor) detectCodeLanguage(id string, force bool) {
	if e.ReadOnly || id == "" {
		return
	}
	b := e.blockByID(id)
	if b == nil || b.Kind != "code" {
		return
	}
	if b.Language != "" && !force && !e.autoCodeLangs[id] {
		return
	}
	lang := guessCodeLanguage(b.Text())
	if lang == "" {
		return
	}
	if lang != b.Language {
		e.Engine.SetLanguage(id, lang)
	}
	if e.autoCodeLangs == nil {
		e.autoCodeLangs = map[string]bool{}
	}
	e.autoCodeLangs[id] = true
}
