package search

import (
	"unicode"
)

// MatchRanges returns every non-overlapping [start,end) byte range in text
// where term matches under opts. It follows the same case-sensitivity and
// whole-word rules as SearchMultiOpts, and is used by the search panel to
// highlight every matched word in a line or path.
func MatchRanges(text, term string, opts Opts) [][2]int {
	q := matchRunes(term, opts.CaseSensitive)
	qLen := len(q)
	if qLen == 0 || text == "" {
		return nil
	}
	runes := []rune(text)
	n := len(runes)
	if qLen > n {
		return nil
	}
	// Byte offset of each rune boundary, so ranges are safe slices of the
	// original string even when it contains multi-byte characters.
	offsets := make([]int, n+1)
	off := 0
	for i, r := range runes {
		offsets[i] = off
		off += len(string(r))
	}
	offsets[n] = off
	var out [][2]int
	for i := 0; i+qLen <= n; {
		ok := true
		for j := 0; j < qLen; j++ {
			r := runes[i+j]
			if !opts.CaseSensitive {
				r = unicode.ToLower(r)
			}
			if r != q[j] {
				ok = false
				break
			}
		}
		if !ok {
			i++
			continue
		}
		if opts.WholeWord {
			if i > 0 && isWordRune(runes[i-1]) {
				i++
				continue
			}
			if i+qLen < n && isWordRune(runes[i+qLen]) {
				i++
				continue
			}
		}
		out = append(out, [2]int{offsets[i], offsets[i+qLen]})
		i += qLen
	}
	return out
}
