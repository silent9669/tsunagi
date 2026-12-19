package shell

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// Box is one dialog: a title in the top border, the body lines, a hairline,
// and a dim footer row of keys. It is the only shape a dialog takes, so
// every dialog in the workspace is drawn and sized the same way.
type Box struct {
	Title  string
	Body   []string
	Footer string
}

// DialogWidth is how wide a dialog should be for the body it has to show:
// its widest line, plus the border and the padding, and no wider than the
// room the page gives it. A dialog is sized by what it must show, so a
// model name and its note are not cut while the terminal has space.
func DialogWidth(b Box, room int) int {
	need := lipgloss.Width(b.Title) + 4
	for _, l := range b.Body {
		need = max(need, lipgloss.Width(l)+4)
	}
	if b.Footer != "" {
		need = max(need, lipgloss.Width(b.Footer)+4)
	}
	return min(max(need, 20), max(room, 20))
}

// Dialog draws a Box w cells wide. Rounded borders on a UTF-8 terminal, plain
// +-| otherwise. Every line is cut to the inner width, so nothing can push
// the box out. The footer is left out when it cannot be read in the width.
func Dialog(th tui.Theme, w int, utf8 bool, b Box) []string {
	w = max(w, 20)
	inner := w - 4
	h, v := "─", "│"
	tl, tr, bl, br := "╭", "╮", "╰", "╯"
	if !utf8 {
		h, v, tl, tr, bl, br = "-", "|", "+", "+", "+", "+"
	}
	border := th.Border
	row := func(text string) string {
		return border.Render(v) + " " + text + strings.Repeat(" ", max(inner-lipgloss.Width(text), 0)) + " " + border.Render(v)
	}
	top := border.Render(tl+h) + " " + clip(sanitize(b.Title), max(inner-2, 1)) + " "
	if rem := w - lipgloss.Width(top) - 1; rem > 0 {
		top += border.Render(strings.Repeat(h, rem))
	}
	out := []string{top + border.Render(tr)}
	for _, l := range b.Body {
		out = append(out, row(lipgloss.NewStyle().MaxWidth(inner).Render(sanitize(l))))
	}
	if f := sanitize(b.Footer); f != "" && lipgloss.Width(f) <= inner {
		out = append(out, row(border.Render(strings.Repeat(h, inner))))
		out = append(out, row(th.Dim.Render(f)))
	}
	out = append(out, border.Render(bl+strings.Repeat(h, w-2)+br))
	return out
}

// Center pads every line on the left so the block sits in the middle of
// width cells. Narrow terminals get no padding.
func Center(lines []string, width int) []string {
	mw := 0
	for _, l := range lines {
		mw = max(mw, lipgloss.Width(l))
	}
	pad := max((width-mw)/2, 0)
	if pad == 0 {
		return lines
	}
	sp := strings.Repeat(" ", pad)
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = sp + l
	}
	return out
}
