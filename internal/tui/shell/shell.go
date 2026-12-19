// Package shell holds the chrome of the tabbed workspace: the brand bar, the
// tab sidebar, the body that never moves between tabs, and the hint row. It
// draws cells; it makes no decisions, so every caller keeps its own state.
package shell

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// Tab is one row of the sidebar.
type Tab struct {
	Key   string
	Icon  string // glyph before the label; empty on a terminal without UTF-8
	Label string
	Badge string // a short dim count or state, right-aligned; "" for none
}

// title is the row's text: icon and label.
func (t Tab) title() string {
	if t.Icon == "" {
		return t.Label
	}
	return t.Icon + " " + t.Label
}

// Layout is the terminal divided into the parts a screen draws in.
type Layout struct {
	W, H   int
	Bar    int // 1 row
	Hints  int // 1 row
	BodyY  int // terminal row of the body's top
	SideW  int // sidebar column, 0 when the terminal is too narrow
	BodyX  int // terminal column of the body
	BodyW  int // body width in cells
	BodyH  int // body height in rows
	inline bool
}

// minSide and minBody size the two-column layout; below them the sidebar
// collapses to an inline tab strip so a small terminal still works.
const (
	minSide = 20 // marker, icon, longest label and a badge in one row
	minBody = 40
)

// Mount divides a terminal into the bar, the optional sidebar, the body and
// the hint row, for the current tab count and width.
func Mount(w, h, tabs int) Layout {
	if w <= 0 || h <= 0 {
		w, h = 80, 24
	}
	l := Layout{W: w, H: h, Bar: 1, Hints: 1}
	body := max(h-3, 1) // bar, one blank, hints
	l.BodyY = 2
	side := 0
	if tabs > 0 && w >= minSide+minBody {
		side = minSide
	}
	if side == 0 || tabs == 0 {
		l.inline = tabs > 0
	}
	l.SideW = side
	l.BodyX = side
	if side > 0 {
		// one column of rule between the columns, then one of breathing room
		l.BodyX = side + 1
		l.BodyW = w - side - 2
	} else {
		l.BodyW = w
	}
	if l.inline {
		body-- // the tab strip takes a row above the body
		l.BodyY++
	}
	l.BodyH = max(body, 1)
	return l
}

// Mounted reports whether the sidebar is a column rather than an inline strip.
func (l Layout) Sidebar() bool { return l.SideW > 0 }

// ContentWidth is the width a body line may fill. It is the whole body: a
// page is given one number, and nothing clamps it again. The old 100-cell
// cap cut model notes short while a third of a wide terminal sat empty.
func (l Layout) ContentWidth() int { return l.BodyW }

// WithBody returns a copy whose body area is the given size, keeping the
// chrome rows the same. Pages call it on every resize so their table or list
// is sized to the space it actually draws in.
func (l Layout) WithBody(w, h int) Layout {
	l.BodyW, l.BodyH = max(w, 1), max(h, 1)
	return l
}

// Sized tells a page the body area it has, so it can size its own table,
// text box or list. The app sends one on every terminal resize.
type Sized struct {
	W, H int
}

// Tabs draws the sidebar; it returns one string per sidebar row, including a
// blank first row so the list starts on the second row. iconStyle colours
// every icon so the symbols stay visible on the inactive rows too.
func Tabs(th tui.Theme, l Layout, tabs []Tab, active int, iconStyle lipgloss.Style) []string {
	marker := "❯ "
	if th.Plain() {
		marker = "> "
	}
	out := make([]string, 0, len(tabs)+3)
	out = append(out, "")
	if l.Sidebar() {
		label := maxLabel(tabs)
		for i, t := range tabs {
			// Comfortable spacing puts a blank row between tabs, so the
			// sidebar reads as separate entries rather than a dense block.
			if th.Spaced && i > 0 {
				out = append(out, "")
			}
			lead := "  "
			style := th.Text
			if i == active {
				lead, style = th.Accent.Render(marker), th.Accent
			}
			line := lead
			if t.Icon != "" {
				line += iconStyle.Render(t.Icon) + " "
			} else {
				line += "  "
			}
			line += style.Render(padRight(sanitize(t.Label), label))
			if badge := sanitize(t.Badge); badge != "" {
				line += " " + th.Dim.Render(badge)
			}
			out = append(out, line)
		}
		return out
	}
	// Inline strip: "❯ ⌂ Home  ≡ Plan  ◈ Providers"
	var cells []string
	for i, t := range tabs {
		style := th.Text
		if i == active {
			style = th.Accent
		}
		cell := ""
		if t.Icon != "" {
			cell = iconStyle.Render(t.Icon) + " "
		}
		cells = append(cells, cell+style.Render(sanitize(t.Label)))
	}
	sep := "   "
	out = append(out, "  "+strings.Join(cells, th.Dim.Render(sep)))
	return out
}

// InlineTabs is the single strip row for a narrow terminal, or "" when the
// sidebar carries the tab list.
func (l Layout) InlineTabs() bool { return l.inline }

func maxLabel(tabs []Tab) int {
	n := 0
	for _, t := range tabs {
		n = max(n, lipgloss.Width(t.Label))
	}
	return n
}

func padRight(s string, n int) string {
	w := lipgloss.Width(s)
	if w >= n {
		return s
	}
	return s + strings.Repeat(" ", n-w)
}

// PadRight pads s to n cells, measuring escape sequences as zero width so a
// styled block lines up beside another.
func PadRight(s string, n int) string { return padRight(s, n) }

// Hint is one key legend pair: a key and what it does.
type Hint struct{ Key, Do string }

// H builds a Hint. Positional literals of a cross-package struct trip vet, so
// call sites use this instead.
func H(key, do string) Hint { return Hint{Key: key, Do: do} }

// Hints draws the bottom row: "j/k move · enter open · q quit". It stays on
// one line. When the row is too narrow it drops pairs, but the last pair is
// placed first and kept: that is the way out (q quit), and a narrow terminal
// must still say how to leave.
func Hints(th tui.Theme, l Layout, hints []Hint) string {
	sep := th.Dim.Render(" · ")
	room := l.W - 2
	cell := func(h Hint) string { return th.Accent.Render(sanitize(h.Key)) + " " + th.Dim.Render(sanitize(h.Do)) }
	width := func(h Hint) int { return lipgloss.Width(h.Key) + 1 + lipgloss.Width(h.Do) }
	var parts []string
	used := 0
	if len(hints) > 0 {
		last := hints[len(hints)-1]
		if width(last) <= room {
			parts = append(parts, cell(last))
			// The three cells of the separator that will stand between the
			// kept pair and any pair fitted in front of it.
			used = width(last) + 3
		}
	}
	rest := hints
	if len(hints) > 0 {
		rest = hints[:len(hints)-1]
	}
	// The pairs that fit go in front of the kept one, in their own order.
	var front []string
	for _, h := range rest {
		add := width(h)
		if len(front) > 0 {
			add += 3
		}
		if used+add > room {
			break
		}
		front = append(front, cell(h))
		used += add
	}
	parts = append(front, parts...)
	return " " + strings.Join(parts, sep)
}

// Frame renders the whole screen: bar, a rule, sidebar and body side by side.
// body and tabs are already split into lines.
func Frame(th tui.Theme, l Layout, bar string, tabs, body []string) string {
	rows := make([]string, 0, l.H)
	rows = append(rows, clip(sanitize(bar), l.W))
	rule := "─"
	if th.Plain() {
		rule = "-"
	}
	rows = append(rows, th.Border.Render(strings.Repeat(rule, l.W)))
	side := tabs
	if !l.Sidebar() {
		side = nil
		if len(tabs) > 0 {
			rows = append(rows, clip(tabs[0], l.W))
		}
	}
	bodyH := l.BodyH
	if !l.Sidebar() {
		bodyH = max(bodyH, 1)
	}
	for i := 0; i < bodyH; i++ {
		var left, right string
		if l.Sidebar() && i < len(side) {
			left = padRight(side[i], l.SideW)
		} else if l.Sidebar() {
			left = strings.Repeat(" ", l.SideW)
		}
		if i < len(body) {
			// A screen owns its text; the frame owns the terminal, so a line
			// wider than the body is cut here rather than wrapping.
			right = clip(body[i], l.BodyW)
		}
		if l.Sidebar() {
			sep := "│"
			if th.Plain() {
				sep = "|"
			}
			rows = append(rows, left+th.Border.Render(sep)+" "+right)
		} else {
			rows = append(rows, right)
		}
	}
	return strings.Join(rows, "\n")
}
