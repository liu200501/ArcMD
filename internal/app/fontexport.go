package app

import (
	"strings"

	"github.com/Ciao1019/ArcMD/internal/prefs"
)

func (a *App) htmlFontCSS() string {
	var css strings.Builder
	// CSS strings escape HTML delimiters too, so a family name cannot close
	// the exported page's style element.
	quote := strings.NewReplacer("<", `\3c `, ">", `\3e `, "&", `\26 `)
	bodyFallback := "sans-serif"
	if a.prefs.FontFamily != "" {
		css.WriteString("body { font-family: ")
		css.WriteString(quote.Replace(prefs.FontFamilyList(a.prefs.FontFamily, "sans-serif")))
		css.WriteString("; }\n")
	} else if base := a.prefs.BodyBaseFamily(); base != "" {
		bodyFallback = base
		css.WriteString("body { font-family: ")
		css.WriteString(quote.Replace(base))
		css.WriteString("; }\n")
	}
	if a.prefs.BodyLatinFamily() != "" {
		css.WriteString(".arcmd-latin { font-family: ")
		css.WriteString(quote.Replace(prefs.FontFamilyChain(bodyFallback, a.prefs.LatinFontFamily, a.prefs.FontFamily)))
		css.WriteString("; }\n")
	}
	if a.prefs.CodeFontFamily != "" {
		css.WriteString("pre, code { font-family: ")
		css.WriteString(quote.Replace(prefs.FontFamilyList(a.prefs.CodeFontFamily, "monospace")))
		css.WriteString("; }\n")
	}
	return css.String()
}
