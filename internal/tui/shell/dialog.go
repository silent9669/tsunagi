package shell

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// Dialog draws a titled box around body lines, w cells wide. Rounded borders
// on a UTF-8 terminal, plain +-| otherwise. Body lines keep their colour but
// are clipped to the inner width so they can never push the box out.
func Dialog(th tui.Theme, w int, utf8 bool, title string, lines []string) []string {
	w = max(w, 20)
	inner := w - 4
	h, v := "─", "│"
	tl, tr, bl, br := "╭", "╮", "╰", "╯"
	if !utf8 {
		h, v, tl, tr, bl, br = "-", "|", "+", "+", "+", "+"
	}
	t := clip(title, max(inner-2, 1))
	top := tl + h + " " + t + " "
	if rem := w - lipgloss.Width(top) - 1; rem > 0 {
		top += strings.Repeat(h, rem)
	}
	top += tr
	body := lipgloss.NewStyle().MaxWidth(inner)
	out := []string{th.Border.Render(top)}
	for _, l := range lines {
		line := body.Render(l)
		line += strings.Repeat(" ", max(inner-lipgloss.Width(line), 0))
		out = append(out, th.Border.Render(v)+" "+line+" "+th.Border.Render(v))
	}
	out = append(out, th.Border.Render(bl+strings.Repeat(h, w-2)+br))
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
