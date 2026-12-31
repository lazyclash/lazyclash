package layout

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

// TextWrap lays out plain text at Unicode line breaks, measuring grapheme
// clusters in terminal cells. The first line can share space with controls.
type TextWrap struct {
	FirstWidth, Width int
	KeepLastClause    bool // Keep a short final instruction on one line.
	KeepASCIITokens   bool // Do not break an address or key at a slash or hyphen.
}

// WrapTokens keeps configuration keys, addresses and CIDRs together whenever
// a whole token fits on one line. The input must be plain text.
func WrapTokens(text string, width int) []string {
	if width <= 0 {
		return nil
	}
	return TextWrap{FirstWidth: width, Width: width, KeepASCIITokens: true}.Lines(text)
}

func (w TextWrap) Lines(body string) []string {
	var lines []string
	limit := w.FirstWidth
	for paragraph := range strings.SplitSeq(body, "\n") {
		for {
			cut, cells, lastBreak, clause := len(paragraph), 0, 0, 0
			graphemes := uniseg.NewGraphemes(paragraph)
			for graphemes.Next() {
				start, end := graphemes.Positions()
				cluster := graphemes.Str()
				cells += ansi.StringWidth(cluster)
				if cells > limit {
					cut = start // A word or identifier may need a hard wrap.
					if lastBreak > 0 && cluster != " " {
						cut = lastBreak
					}
					// Keep a short Chinese instruction together when it fits
					// on the next line without adding an extra row.
					if w.KeepLastClause && clause > 0 && ansi.StringWidth(paragraph[clause:]) <= w.Width {
						cut = clause
					}
					if cut == 0 && limit == w.Width {
						cut = end // Always advance, even at a single-cell width.
					}
					break
				}
				if graphemes.LineBreak() != uniseg.LineDontBreak {
					if w.KeepASCIITokens && end < len(paragraph) && tokenByte(paragraph[end-1]) && tokenByte(paragraph[end]) {
						continue
					}
					lastBreak = end
					if cluster == "，" || cluster == "。" {
						clause = end
					}
				}
			}
			lines = append(lines, strings.TrimRight(paragraph[:cut], " "))
			paragraph = strings.TrimLeft(paragraph[cut:], " ")
			limit = w.Width
			if paragraph == "" {
				break
			}
		}
	}
	return lines
}

func tokenByte(c byte) bool { return c >= '!' && c <= '~' }
