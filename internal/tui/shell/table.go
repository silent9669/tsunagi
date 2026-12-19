package shell

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// Cell is one column of a table row. Style is applied by the caller through
// Tone, because lipgloss.Style is not comparable; the table owns only layout.
type Cell struct {
	Text  string
	Tone  Tone
	Align string // "right" pads on the left; "" left-aligns
}

// Tone picks which theme role colours a cell.
type Tone int

const (
	ToneText Tone = iota
	ToneDim
	ToneAccent
	ToneOK
	ToneWarn
	ToneErr
)

func (t Table) style(tone Tone) lipgloss.Style {
	switch tone {
	case ToneDim:
		return t.th.Dim
	case ToneAccent:
		return t.th.Accent
	case ToneOK:
		return t.th.OK
	case ToneWarn:
		return t.th.Warn
	case ToneErr:
		return t.th.Err
	}
	return t.th.Text
}

// NodeKind is what a table row does when chosen.
type NodeKind int

const (
	NodeRow    NodeKind = iota // an item, chosen by enter or a click
	NodeAction                 // a row-shaped command, such as "+ Add target"
	NodeHead                   // a dim section label
	NodeNote                   // a dim one-line explanation
	NodeDim                    // one blank row, used to separate groups
)

// Node is one table row. ID identifies the item across reorders: the table
// keeps the cursor on it, so moving a row never loses your place.
type Node struct {
	Kind   NodeKind
	ID     string
	Cells  []Cell
	Detail string // dim right-hand note, or a paragraph for a note row
}

// Table is a scrollable, selectable table whose selection follows an ID.
// It is deliberately dumb: it does not know what a row means, only how to
// draw it and how to move a cursor through it.
type Table struct {
	Nodes  []Node
	ID     string // the selected row's ID, "" means the first selectable one
	Top    int
	Held   string // the ID picked up for reordering, "" when nothing is held
	th     tui.Theme
	Width  int
	Height int
}

// NewTable builds an empty table sized to the body.
func NewTable(th tui.Theme, w, h int) Table {
	return Table{th: th, Width: max(w, 10), Height: max(h, 1)}
}

// SetRows replaces the rows but keeps the selection on the same ID when it
// still exists; otherwise it moves to the first selectable row.
func (t *Table) SetRows(nodes []Node) {
	t.Nodes = nodes
	if !t.Index(t.ID) {
		t.ID = t.firstSelectable()
	}
	t.reveal()
}

// Index sets the cursor to the row with id and reports whether it exists.
// It does not require the row to be selectable, so a heading can be kept.
func (t *Table) Index(id string) bool {
	for _, n := range t.Nodes {
		if n.ID == id {
			t.ID = id
			t.reveal()
			return true
		}
	}
	return false
}

// Select moves the cursor to a selectable row with id, keeping it in view.
func (t *Table) Select(id string) bool {
	for _, n := range t.Nodes {
		if n.ID == id && n.Kind != NodeHead && n.Kind != NodeNote {
			t.ID = id
			t.reveal()
			return true
		}
	}
	return false
}

// Selected returns the row under the cursor, only when it is actionable.
func (t Table) Selected() (Node, bool) {
	if n, ok := t.row(); ok && (n.Kind == NodeRow || n.Kind == NodeAction) {
		return n, true
	}
	return Node{}, false
}

// row returns whatever sits at the cursor, headings included.
func (t Table) row() (Node, bool) {
	for _, n := range t.Nodes {
		if n.ID == t.ID {
			return n, true
		}
	}
	if len(t.Nodes) > 0 {
		return t.Nodes[0], true
	}
	return Node{}, false
}

func (t *Table) firstSelectable() string {
	for _, n := range t.Nodes {
		if n.Kind == NodeRow || n.Kind == NodeAction {
			return n.ID
		}
	}
	return ""
}

func (t *Table) pos() int {
	for i, n := range t.Nodes {
		if n.ID == t.ID {
			return i
		}
	}
	return 0
}

// Move steps the cursor d rows, skipping headings and notes. A step that
// would leave the list stops there rather than wrapping: wrapping made a
// burst of the same key linger on one row and silently swallow the rest,
// which is exactly what a held key does in a real terminal.
func (t *Table) Move(d int) {
	n := len(t.Nodes)
	if n == 0 || d == 0 {
		return
	}
	step := 1
	if d < 0 {
		step = -1
	}
	i := t.pos()
	for k := 0; k < abs(d); k++ {
		j := i
		moved := false
		for j+step >= 0 && j+step < n {
			j += step
			if t.Nodes[j].Kind == NodeRow || t.Nodes[j].Kind == NodeAction {
				i, moved = j, true
				break
			}
		}
		if !moved {
			break
		}
	}
	t.ID = t.Nodes[i].ID
	t.reveal()
}

// Page moves by one screen, half by half of one.
func (t *Table) Page(d int)     { t.Move(d * max(t.Height-2, 1)) }
func (t *Table) HalfPage(d int) { t.Move(d * max((t.Height-2)/2, 1)) }

// Home and End jump to the first and last selectable row.
func (t *Table) Home() {
	if id := t.firstSelectable(); id != "" {
		t.ID = id
		t.reveal()
	}
}

func (t *Table) End() {
	for i := len(t.Nodes) - 1; i >= 0; i-- {
		if n := t.Nodes[i]; n.Kind == NodeRow || n.Kind == NodeAction {
			t.ID = n.ID
			t.reveal()
			return
		}
	}
}

// Hold picks up the selected row for reordering.
func (t *Table) Hold() bool {
	n, ok := t.Selected()
	if !ok || n.Kind != NodeRow {
		return false
	}
	t.Held = n.ID
	return true
}

// Drop puts down the held row.
func (t *Table) Drop() {
	t.Held = ""
}

// Carried reports whether a row is currently held.
func (t Table) Carried() bool { return t.Held != "" }

// Shift moves the selected row by delta places, carrying the cursor with it.
// It is the one operation that changes row order, so the grab and the plain
// key both go through it and cannot disagree.
func (t *Table) Shift(delta int) bool {
	i := t.pos()
	if i < 0 || i >= len(t.Nodes) {
		return false
	}
	if t.Nodes[i].Kind != NodeRow {
		return false
	}
	j := i + delta
	// step over headings and notes so a row never lands inside a section label
	for j >= 0 && j < len(t.Nodes) && t.Nodes[j].Kind != NodeRow {
		j += delta
	}
	if j < 0 || j >= len(t.Nodes) {
		return false
	}
	t.Nodes[i], t.Nodes[j] = t.Nodes[j], t.Nodes[i]
	t.ID = t.Nodes[j].ID
	t.reveal()
	return true
}

// reveal scrolls the window so the selected row, or the heading that
// introduces it, is visible.
func (t *Table) reveal() {
	if t.Height < 1 {
		return
	}
	i := t.pos()
	room := t.rowsRoom()
	if i < t.Top {
		t.Top = i
		if i > 0 && t.Nodes[i-1].Kind == NodeHead {
			t.Top = i - 1
		}
	}
	if i >= t.Top+room {
		t.Top = i - room + 1
	}
	if mx := len(t.Nodes) - room; t.Top > max(mx, 0) {
		t.Top = max(mx, 0)
	}
	t.Top = max(t.Top, 0)
}

// rowsRoom is how many rows fit once the "N more" indicators are allowed
// for, and on a comfortable theme the blank row between each pair of rows.
func (t Table) rowsRoom() int {
	room := t.Height
	if len(t.Nodes) > room && room > 2 {
		room -= 2
	}
	if t.th.Spaced {
		room = (room + 1) / 2
	}
	return max(room, 1)
}

// RowAt maps a body row to the terminal-relative index of the node drawn
// there, for mouse hit-testing. It accounts for the scrolled indicators.
func (t Table) RowAt(y int) (int, bool) {
	vis := t.Height
	if t.Top > 0 {
		y--
		vis--
	}
	if y < 0 || y >= vis {
		return 0, false
	}
	if t.th.Spaced {
		if y%2 == 1 {
			return 0, false // a blank row between two nodes
		}
		y /= 2
	}
	i := t.Top + y
	if i >= len(t.Nodes) {
		return 0, false
	}
	return i, true
}

// View draws the visible rows: cursor, columns padded to the widest cell in
// view, and the dim detail on the right.
func (t Table) View() string {
	t.reveal()
	if len(t.Nodes) == 0 {
		return ""
	}
	room := t.rowsRoom()
	end := min(len(t.Nodes), t.Top+room)
	widths := t.columnWidths(t.Top, end)
	var rows []string
	if t.Top > 0 {
		rows = append(rows, "  "+t.th.Dim.Render("↑ "+itoa(t.Top)+" more"))
	}
	for i := t.Top; i < end; i++ {
		if t.th.Spaced && i > t.Top {
			rows = append(rows, "")
		}
		rows = append(rows, t.rowLine(t.Nodes[i], widths, t.Nodes[i].ID == t.ID))
	}
	if rest := len(t.Nodes) - end; rest > 0 {
		rows = append(rows, "  "+t.th.Dim.Render("↓ "+itoa(rest)+" more"))
	}
	return strings.Join(rows, "\n")
}

// columnWidths measures only the visible window, so a large provider list
// costs nothing to draw.
func (t Table) columnWidths(from, to int) []int {
	var widths []int
	for _, n := range t.Nodes[from:to] {
		// Only item rows share columns. A heading, a note or an action row
		// sits on its own; measuring one of them here made "+ Add target"
		// widen the rank column and pushed every row's number to the right.
		if n.Kind != NodeRow {
			continue
		}
		for c, cell := range n.Cells {
			if c >= len(widths) {
				widths = append(widths, 0)
			}
			if w := lipgloss.Width(cell.Text); w > widths[c] {
				widths[c] = w
			}
		}
	}
	// A long column must not push the others off the row. When they do not
	// all fit, the first column gives up its cells last: it is the one the
	// row is about (a model name, a provider), where the others are a rank,
	// a state and a short note.
	over := totalWidth(widths) + 2*len(widths) - 1 + 2 - t.Width
	for over > 0 && totalWidth(widths) > 0 {
		victim := -1
		for i := len(widths) - 1; i >= 0; i-- {
			if i == 0 {
				continue // the first column is the last to shrink
			}
			if widths[i] > 4 {
				victim = i
				break
			}
		}
		if victim < 0 {
			// Nothing else can give: the first column takes the rest.
			cut := min(over, max(widths[0]-1, 0))
			widths[0] -= cut
			over -= cut
			if cut == 0 {
				break
			}
			continue
		}
		cut := min(over, widths[victim]-4)
		widths[victim] -= cut
		over -= cut
	}
	return widths
}

// fit cuts s to w cells with an ellipsis, or to nothing when w is not
// positive. Unlike clip it never returns a line wider than w.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	return clip(s, w)
}

func totalWidth(ws []int) int {
	n := 0
	for _, w := range ws {
		n += w
	}
	return n
}

func (t Table) rowLine(n Node, widths []int, sel bool) string {
	switch n.Kind {
	case NodeDim:
		return ""
	case NodeHead:
		line := "  " + t.th.Accent.Render(clip(sanitize(n.ID), t.Width-2))
		// A heading may carry a count on the right, such as how many of a
		// provider's models are checked. It is dropped when it does not fit,
		// so the heading itself is never pushed off the row.
		if d := sanitize(n.Detail); d != "" && 2+lipgloss.Width(n.ID)+2+lipgloss.Width(d) < t.Width {
			line += strings.Repeat(" ", 2) + t.th.Dim.Render(d)
		}
		return line
	case NodeNote:
		return "  " + t.th.Dim.Render(clip(sanitize(n.Detail), t.Width-2))
	}
	marker := "  "
	if sel {
		marker = t.th.Accent.Render("❯ ")
		if t.th.Plain() {
			marker = "> "
		}
	}
	held := ""
	if t.Held != "" && n.ID == t.Held {
		held = t.th.Accent.Render("▸ ")
	} else if t.Held != "" {
		held = "  "
	}
	var b strings.Builder
	b.WriteString(marker)
	if t.Held != "" {
		b.WriteString(held)
	}
	used := lipgloss.Width(marker) + lipgloss.Width(held)
	if n.Kind == NodeAction {
		for c, cell := range n.Cells {
			if c > 0 {
				b.WriteString("  ")
				used += 2
			}
			text := fit(sanitize(cell.Text), max(t.Width-used, 0))
			b.WriteString(t.style(cell.Tone).Render(text))
			used += lipgloss.Width(text)
		}
		// As with a row: the note is cut to the room that is left, not dropped.
		if n.Detail != "" {
			if text := fit(sanitize(n.Detail), t.Width-used-2); text != "" {
				b.WriteString("  " + t.th.Dim.Render(text))
			}
		}
		return strings.TrimRight(b.String(), " ")
	}
	// The first column is short and fixed (a rank, a count): one cell of
	// padding keeps its numbers on the cursor line instead of floating.
	for c, cell := range n.Cells {
		w := 0
		if c < len(widths) {
			w = widths[c]
		}
		// The last column is the last thing on the row: padding it to the
		// widest cell in view only pushes the note away from its own row.
		if c == len(n.Cells)-1 {
			w = lipgloss.Width(cell.Text)
		}
		gap := 2
		if c == 0 {
			gap = 1
		}
		// The row must fit: a column gets what is left of the row, and
		// never more.
		w = min(w, max(t.Width-used-gap, 0))
		text := fit(sanitize(cell.Text), w)
		pad := strings.Repeat(" ", max(w-lipgloss.Width(text), 0))
		style := t.style(cell.Tone)
		if cell.Align == "right" {
			b.WriteString(style.Render(pad + text))
		} else {
			b.WriteString(style.Render(text + pad))
		}
		used += w
		if c < len(n.Cells)-1 {
			b.WriteString(strings.Repeat(" ", gap))
			used += gap
		}
	}
	// The note takes the room the columns left. It is cut to fit rather
	// than dropped whole when it is long, so a note is shown whenever the
	// row has a spare cell for it.
	if n.Detail != "" {
		if text := fit(sanitize(n.Detail), t.Width-used-2); text != "" {
			b.WriteString(strings.Repeat(" ", min(2, max(t.Width-used, 0))))
			b.WriteString(t.th.Dim.Render(text))
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// clip truncates s to w cells with an ellipsis. It never answers wider
// than w: a line that has room for one cell gets the ellipsis alone rather
// than the whole word, and one with no room gets nothing.
func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if n+rw > w-1 {
			break
		}
		b.WriteRune(r)
		n += rw
	}
	return b.String() + "…"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	if neg {
		return "-" + string(d)
	}
	return string(d)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
