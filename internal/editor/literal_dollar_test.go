package editor

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLiteralDollarBesideInlineFormula(t *testing.T) {
	for _, tc := range []struct{ source, visible, formula string }{
		{`\$$x\_b$`, `$$x\_b$`, `x\_b`},
		{`$x\_b$\$`, `$x\_b$$`, `x\_b`},
		{`😀\$$x\_b$\$`, `😀$$x\_b$$`, `x\_b`},
		{`$x\$y$`, `$x\$y$`, `x\$y`},
	} {
		t.Run(tc.source, func(t *testing.T) {
			for _, noPair := range []bool{false, true} {
				e, tt := newTester("")
				focus(e, tt)
				changeOptions(e, func(o *Options) { o.NoAutoPair = noPair })
				typeKeys(tt, tc.source)
				check := func(e *Editor) {
					t.Helper()
					b := e.Doc.Blocks[0]
					tokens := inlineTokensInBlock(b, b.Text())
					if b.Kind != "paragraph" || b.Text() != tc.visible || len(tokens) != 1 || tokens[0].source != tc.formula {
						t.Fatalf("NoAutoPair=%v: got %q, tokens %+v, runs %+v", noPair, b.Text(), tokens, b.Runs)
					}
					if objects := e.rows[0].layout.objects; len(objects) != 1 || objects[0].box == nil {
						t.Fatalf("NoAutoPair=%v: expected one rendered formula, got %+v", noPair, objects)
					}
				}
				check(e)
				md := ExportMarkdown(e.Committed())
				if md != tc.source+"\n" {
					t.Fatalf("NoAutoPair=%v: exported %q", noPair, md)
				}
				reopened, _ := newTester(md)
				check(reopened)
			}
		})
	}
}

func TestLiteralDollarPairStaysInParagraph(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, `\$\$`)
	tt.Key(0, ui.KeyEnter)
	if b := e.Doc.Blocks[0]; b.Kind != "paragraph" || b.Text() != "$$" {
		t.Fatalf("literal dollars became %s %q", b.Kind, b.Text())
	}
}
