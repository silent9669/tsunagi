package shell

import (
	"strings"
	"testing"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/silent9669/tsunagi/internal/tui"
)

func theme(t *testing.T) tui.Theme {
	t.Helper()
	th, err := tui.NewTheme("colour", colorprofile.TrueColor)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

// widths and heights sweep the same grid the old screens were tested on, so
// the new chrome cannot regress a small terminal.
var widths = []int{20, 30, 40, 50, 60, 80, 100, 120, 160}
var heights = []int{6, 8, 10, 12, 16, 20, 24, 30, 36, 44, 60}

func TestFrameNeverOverflowsTheTerminal(t *testing.T) {
	th := theme(t)
	tabs := []Tab{{Key: "home", Label: "Home"}, {Key: "plan", Label: "Plan"}, {Key: "providers", Label: "Providers"}}
	for _, w := range widths {
		for _, h := range heights {
			l := Mount(w, h, len(tabs))
			bar := th.BrandBar("dev", "Plan", w, true)
			body := []string{"  plan body content that is fairly long here", "  second line"}
			out := Frame(th, l, bar, Tabs(th, l, tabs, 1, th.Accent), body)
			lines := strings.Split(out, "\n")
			if len(lines) > h {
				t.Errorf("%dx%d: %d rows, want <= %d", w, h, len(lines), h)
			}
			for i, ln := range lines {
				if got := lipgloss.Width(ln); got > w {
					t.Errorf("%dx%d: row %d is %d cells wide: %q", w, h, i, got, ln)
				}
			}
		}
	}
}

func TestMountCollapsesTheSidebarOnANarrowTerminal(t *testing.T) {
	if l := Mount(120, 30, 5); !l.Sidebar() || l.SideW != minSide {
		t.Errorf("wide mount = %+v, want a sidebar", l)
	}
	l := Mount(50, 20, 5)
	if l.Sidebar() {
		t.Fatalf("narrow mount kept a sidebar: %+v", l)
	}
	if !l.InlineTabs() {
		t.Error("a narrow mount with tabs must draw them inline")
	}
	if l.BodyW != 50 {
		t.Errorf("body width = %d, want the whole terminal", l.BodyW)
	}
	l = Mount(50, 20, 0)
	if l.InlineTabs() {
		t.Errorf("one screen needs no tab strip: %+v", l)
	}
}

func plan(ids ...string) []Node {
	var out []Node
	for i, id := range ids {
		role := "fallback"
		if i == 0 {
			role = "primary"
		}
		out = append(out, Node{Kind: NodeRow, ID: id, Cells: []Cell{
			{Text: itoa(i + 1), Tone: ToneDim},
			{Text: id},
			{Text: role, Tone: ToneDim},
		}})
	}
	return out
}

// TestShiftKeepsTheCursorOnTheMovedRow is the bug the old list had: after a
// reorder the cursor jumped to another row, so the next press moved the wrong
// target. The cursor must stay on the row you moved.
func TestShiftKeepsTheCursorOnTheMovedRow(t *testing.T) {
	th := theme(t)
	tb := NewTable(th, 80, 10)
	tb.SetRows(plan("a", "b", "c"))
	if !tb.Select("b") {
		t.Fatal("could not select b")
	}
	if !tb.Shift(-1) {
		t.Fatal("shift refused")
	}
	got, ok := tb.Selected()
	if !ok || got.ID != "b" {
		t.Fatalf("after moving up, selected = %q (ok=%v), want b", got.ID, ok)
	}
	if tb.Nodes[0].ID != "b" || tb.Nodes[1].ID != "a" {
		t.Fatalf("order = %s,%s, want b,a", tb.Nodes[0].ID, tb.Nodes[1].ID)
	}
	if !tb.Shift(1) {
		t.Fatal("shift down refused")
	}
	if tb.Nodes[0].ID != "a" || tb.Nodes[1].ID != "b" {
		t.Fatalf("order back = %s,%s, want a,b", tb.Nodes[0].ID, tb.Nodes[1].ID)
	}
}

func TestShiftSkipsHeadingsAndStopsAtEdges(t *testing.T) {
	th := theme(t)
	tb := NewTable(th, 80, 20)
	tb.SetRows([]Node{
		{Kind: NodeRow, ID: "a", Cells: []Cell{{Text: "a"}}},
		{Kind: NodeHead, ID: "GRP"},
		{Kind: NodeRow, ID: "b", Cells: []Cell{{Text: "b"}}},
	})
	tb.Select("b")
	if !tb.Shift(-1) {
		t.Fatal("shift refused")
	}
	for _, n := range tb.Nodes {
		if n.Kind == NodeHead {
			if got := tb.Nodes[0].ID; got != "b" {
				t.Fatalf("row landed after a heading: %s", got)
			}
		}
	}
	if tb.Shift(-1) {
		t.Fatal("shift past the first row should refuse")
	}
	if tb.Shift(5) {
		t.Fatal("shift past the last row should refuse")
	}
}

func TestHoldAndDropCarryARow(t *testing.T) {
	th := theme(t)
	tb := NewTable(th, 80, 10)
	tb.SetRows(plan("a", "b"))
	tb.Select("a")
	if !tb.Hold() || !tb.Carried() {
		t.Fatal("hold did not pick up the row")
	}
	if tb.Shift(1); tb.Nodes[0].ID != "b" || tb.Nodes[1].ID != "a" {
		t.Fatalf("order = %s,%s, want b,a", tb.Nodes[0].ID, tb.Nodes[1].ID)
	}
	tb.Drop()
	if tb.Carried() {
		t.Fatal("drop left the row carried")
	}
	// an action row cannot be picked up for reordering
	tb.SetRows([]Node{{Kind: NodeAction, ID: "add", Cells: []Cell{{Text: "+ Add target"}}}})
	if tb.Hold() {
		t.Fatal("an action row was picked up")
	}
}

func TestMoveSkipsHeadingsAndNotes(t *testing.T) {
	th := theme(t)
	tb := NewTable(th, 80, 10)
	tb.SetRows([]Node{
		{Kind: NodeHead, ID: "READY"},
		{Kind: NodeRow, ID: "a"},
		{Kind: NodeNote, ID: "note"},
		{Kind: NodeHead, ID: "FREE"},
		{Kind: NodeRow, ID: "b"},
	})
	if _, ok := tb.Selected(); ok {
		// the cursor starts on the first selectable row
		if n, _ := tb.Selected(); n.ID != "a" {
			t.Fatalf("start = %q, want a", n.ID)
		}
	}
	tb.Move(1)
	if n, ok := tb.Selected(); !ok || n.ID != "b" {
		t.Fatalf("after one step = %v, want b", n)
	}
	tb.Move(1) // at the end the cursor stays put rather than wrapping
	if n, _ := tb.Selected(); n.ID != "b" {
		t.Fatalf("past the last row = %q, want b to stay selected", n.ID)
	}
}

func TestScrollIndicatorsAppearWhenTheWindowIsShort(t *testing.T) {
	th := theme(t)
	var ids []string
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		ids = append(ids, id)
	}
	tb := NewTable(th, 80, 5)
	tb.SetRows(plan(ids...))
	out := tb.View()
	lines := strings.Split(out, "\n")
	if len(lines) > 5 {
		t.Errorf("view = %d rows, want <= 5", len(lines))
	}
	if !strings.Contains(out, "more") {
		t.Errorf("no scroll indicator in:\n%s", out)
	}
}

func TestHintsShrinkInsteadOfOverflowing(t *testing.T) {
	th := theme(t)
	hints := []Hint{{"j/k", "move"}, {"space", "grab"}, {"J/K", "swap"}, {"a", "add"}, {"d", "remove"}, {"enter", "start"}, {"q", "quit"}}
	for _, w := range widths {
		l := Mount(w, 20, 2)
		out := Hints(th, l, hints)
		if lipgloss.Width(out) > w {
			t.Errorf("width %d: hints are %d cells", w, lipgloss.Width(out))
		}
	}
}

// TestMoveDoesNotWrap is the bug a burst of keys exposed: wrapping made a
// held "k" stay on one row and swallow every extra press in the same batch.
func TestMoveDoesNotWrap(t *testing.T) {
	th := theme(t)
	tb := NewTable(th, 80, 20)
	tb.SetRows(plan("a", "b"))
	tb.Select("a")
	tb.Move(-1)
	if n, _ := tb.Selected(); n.ID != "a" {
		t.Errorf("moved past the top to %q", n.ID)
	}
	tb.Move(1)
	tb.Move(1)
	if n, _ := tb.Selected(); n.ID != "b" {
		t.Errorf("moved past the bottom to %q", n.ID)
	}
	// two steps from b and two back is still b: each press counts
	tb.Move(-2)
	if n, _ := tb.Selected(); n.ID != "a" {
		t.Errorf("two steps up landed on %q", n.ID)
	}
}

// strip removes colour escapes so a test can measure the cells a row draws.
func strip(s string) string {
	var b strings.Builder
	esc := false
	for _, r := range s {
		switch {
		case r == '\x1b':
			esc = true
		case esc && (r == 'm' || r == 'K'):
			esc = false
		case !esc:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// planRows is the shape of the Plan and Home tables: a right-aligned rank,
// then the model, the provider, the state and the role.
func planRows() []Node {
	return []Node{
		{Kind: NodeRow, ID: "a", Cells: []Cell{
			{Text: "1", Align: "right"}, {Text: "mistral-large-latest"}, {Text: "mistral", Tone: ToneDim},
			{Text: "verified", Tone: ToneOK}, {Text: "primary", Tone: ToneDim}}},
		{Kind: NodeRow, ID: "b", Cells: []Cell{
			{Text: "2", Align: "right"}, {Text: "deepseek-v4-1-flash-1017-ultrafast-extended"}, {Text: "tokenharbor", Tone: ToneDim},
			{Text: "not on tier", Tone: ToneErr}, {Text: "fallback 1", Tone: ToneDim}},
			Detail: "this key's tier does not include it"},
	}
}

// modelRows is the shape of a provider page's model list.
func modelRows() []Node {
	return []Node{
		{Kind: NodeRow, ID: "a", Cells: []Cell{{Text: "deepseek-v4-1-flash-1017-ultrafast-extended"}, {Text: "not on tier", Tone: ToneErr}},
			Detail: "this model is not available to this key because it is not in your plan tier"},
		{Kind: NodeRow, ID: "b", Cells: []Cell{{Text: "mistral-large-latest"}, {Text: "verified", Tone: ToneOK}}},
	}
}

// TestNoRowIsWiderThanTheTable is the layout rule: a table is given one
// width and never draws past it. Rows used to overrun the body on narrow
// terminals, where the frame then cut the right-hand columns away.
func TestNoRowIsWiderThanTheTable(t *testing.T) {
	th := theme(t)
	shapes := map[string][]Node{"plan": planRows(), "models": modelRows()}
	for name, rows := range shapes {
		for _, w := range widths {
			tb := NewTable(th, w, 10)
			tb.SetRows(append([]Node{}, rows...))
			for _, l := range strings.Split(tb.View(), "\n") {
				if n := lipgloss.Width(strip(l)); n > w {
					t.Errorf("%s at %d cells: a row is %d cells: %q", name, w, n, strip(l))
				}
			}
			// An action row obeys the same rule.
			tb.SetRows([]Node{{Kind: NodeAction, ID: "add", Cells: []Cell{{Text: "+ Add target with an unusually long label here"}},
				Detail: "choose a provider, then its model"}})
			for _, l := range strings.Split(tb.View(), "\n") {
				if n := lipgloss.Width(strip(l)); n > w {
					t.Errorf("%s at %d cells: a row is %d cells: %q", name, w, n, strip(l))
				}
			}
		}
	}
}

// TestColumnsStayAlignedAcrossRows: every row in a table pads its cells to
// the same column widths, so the columns line up under one another.
func TestColumnsStayAlignedAcrossRows(t *testing.T) {
	th := theme(t)
	for _, w := range []int{80, 120} {
		tb := NewTable(th, w, 10)
		rows := planRows()
		tb.SetRows(append([]Node{}, rows...))
		ws := tb.columnWidths(0, len(tb.Nodes))
		if len(ws) != 5 {
			t.Fatalf("%d cells: %d columns, want 5", w, len(ws))
		}
		// The rank column holds one-digit ranks only; a long model name on
		// another row must not widen it.
		if ws[0] > 2 {
			t.Errorf("%d cells: the rank column is %d cells wide, want at most 2", w, ws[0])
		}
		if ws[1] < 8 {
			t.Errorf("%d cells: the model column is %d cells wide, too narrow to name a model", w, ws[1])
		}
		// Both rows are drawn with the same widths, so each column holds
		// the same cells on both rows. The rows are cut at the offsets the
		// widths give, in cells rather than bytes: the cursor marker is one
		// cell and three bytes. No text is searched for, because a model
		// name can contain its provider's name.
		first := []rune(strip(tb.rowLine(tb.Nodes[0], ws, true)))
		second := []rune(strip(tb.rowLine(tb.Nodes[1], ws, false)))
		start, end := 2, 2
		for c, width := range ws {
			start, end = end, end+width
			cell := func(row []rune) string {
				return string(row[min(start, len(row)):min(end, len(row))])
			}
			want := []string{tb.Nodes[0].Cells[c].Text, tb.Nodes[1].Cells[c].Text}
			for i, row := range [][]rune{first, second} {
				// A left-aligned cell is padded on the right and a
				// right-aligned one on the left, and a cell may be cut
				// when the row is too narrow. Either way, what is drawn
				// in the column must be the start of that row's own cell.
				got := strings.TrimSpace(cell(row))
				// A cut cell ends with the ellipsis.
				drawn := strings.TrimSuffix(got, "…")
				if drawn != "" && !strings.HasPrefix(want[i], drawn) {
					t.Errorf("%d cells: column %d draws %q, want the start of %q:\n%s\n%s",
						w, c, got, want[i], string(first), string(second))
				}
			}
			if c == 0 {
				end++
			} else {
				end += 2
			}
		}
	}
}

// TestTheRankColumnStaysNarrow is what the plan looks like: the rank sits
// next to the cursor and the model follows it, however long another row's
// model name is.
func TestTheRankColumnStaysNarrow(t *testing.T) {
	th := theme(t)
	for _, w := range widths {
		tb := NewTable(th, w, 10)
		tb.SetRows(planRows())
		line := strip(tb.View())
		if n := lipgloss.Width(line); n == 0 {
			continue
		}
		if !strings.HasPrefix(line, "❯ 1 ") && !strings.HasPrefix(line, "> 1 ") {
			t.Errorf("%d cells: the rank does not follow the cursor: %q", w, line)
		}
	}
}

// TestALongNoteIsCutNotDropped: a row with room for part of its note shows
// that part. The note used to be dropped whole, which left a wide terminal
// with an empty right-hand side.
func TestALongNoteIsCutNotDropped(t *testing.T) {
	th := theme(t)
	tb := NewTable(th, 120, 10)
	tb.SetRows(modelRows())
	line := strip(tb.View())
	if !strings.Contains(line, "this model is not available") || !strings.Contains(line, "…") {
		t.Errorf("at 120 cells the note should be shown in part:\n%s", line)
	}
	if n := lipgloss.Width(line); n > 120 {
		t.Errorf("the row is %d cells, want at most 120", n)
	}
}

// TestClipNeverAnswersWiderThanAsked covers the helper every shortened line
// goes through, including the small widths that used to return nothing.
func TestClipNeverAnswersWiderThanAsked(t *testing.T) {
	for _, s := range []string{"deepseek-v4-1-flash", "éééééééééé", "日本語モデル", "x"} {
		for w := 0; w <= 40; w++ {
			if got := lipgloss.Width(clip(s, w)); got > w {
				t.Errorf("clip(%q, %d) is %d cells", s, w, got)
			}
		}
	}
	if got := clip("abcdef", 3); got != "ab…" {
		t.Errorf("clip(\"abcdef\", 3) = %q, want ab…", got)
	}
}

// TestDialogRowsAreOneWidth: every row of a dialog is as wide as its top
// border, whatever the lines inside it and however wide the box is asked
// to be. The footer is drawn by the same renderer as the body, so it
// cannot push the box out; it used to be spliced into the body's output.
func TestDialogRowsAreOneWidth(t *testing.T) {
	th := theme(t)
	long := strings.Repeat("model-name-", 20)
	for _, utf8 := range []bool{true, false} {
		for _, w := range append([]int{0, 12}, widths...) {
			b := Box{
				Title:  "Change model · a provider with a long name",
				Body:   []string{"› type to filter", "", long, th.Err.Render("an error line that is far too long to fit") + long},
				Footer: "↑↓ move · enter choose · esc back",
			}
			for _, l := range Dialog(th, w, utf8, b) {
				if got := lipgloss.Width(l); got > max(w, 20) {
					t.Errorf("utf8=%v w=%d: a dialog row is %d cells: %q", utf8, w, got, strip(l))
				}
			}
			rows := Dialog(th, w, utf8, b)
			first := lipgloss.Width(rows[0])
			for _, l := range rows[1:] {
				if got := lipgloss.Width(l); got != first {
					t.Errorf("utf8=%v w=%d: a row is %d cells, the top is %d: %q", utf8, w, got, first, strip(l))
				}
			}
		}
	}
}

// TestDialogWidthFollowsTheContent: a dialog is as wide as its widest line
// needs, and no wider than the room it is given.
func TestDialogWidthFollowsTheContent(t *testing.T) {
	// A dialog is never narrower than 20 cells, so the content is wider
	// than that: the footer here is the widest line.
	footer := "↑↓ move · enter choose · esc back"
	b := Box{Title: "Add target", Body: []string{"a short line"}, Footer: footer}
	if got, want := DialogWidth(b, 80), lipgloss.Width(footer)+4; got != want {
		t.Errorf("a short dialog is %d cells, want %d", got, want)
	}
	long := Box{Body: []string{strings.Repeat("x", 60)}}
	if got := DialogWidth(long, 80); got != 64 {
		t.Errorf("a 60-cell line gives a %d-cell dialog, want 64", got)
	}
	if got := DialogWidth(long, 40); got != 40 {
		t.Errorf("a long line in 40 cells of room gives %d, want 40", got)
	}
	if got := DialogWidth(Box{}, 8); got != 20 {
		t.Errorf("no room at all gives %d, want the 20-cell minimum", got)
	}
}

// TestHintsKeepTheWayOut: a narrow row drops pairs, but never q quit while
// it would fit, so a small terminal still says how to leave.
func TestHintsKeepTheWayOut(t *testing.T) {
	th := theme(t)
	hints := []Hint{H("j/k", "move"), H("space", "grab"), H("J/K", "swap"), H("a", "add"), H("d", "remove"), H("q", "quit")}
	for _, w := range []int{40, 60, 80, 100, 120, 160} {
		l := Mount(w, 20, 2)
		out := strip(Hints(th, l, hints))
		if lipgloss.Width(out) > w {
			t.Errorf("%d cells: the hint row is %d cells: %q", w, lipgloss.Width(out), out)
		}
		if strings.Contains(out, "\n") {
			t.Errorf("%d cells: the hint row wraps: %q", w, out)
		}
		if !strings.Contains(out, "q quit") {
			t.Errorf("%d cells: the hint row lost q quit: %q", w, out)
		}
		if !strings.Contains(out, "j/k move") {
			t.Errorf("%d cells: the hint row lost the first pair: %q", w, out)
		}
	}
}

// TestRenderBoundaryDropsControlSequences: a table cell, a note, a heading,
// a dialog title or a sidebar label carrying a terminal control sequence
// cannot put it on the screen, even if the caller did not clean it first.
// The colour styling the renderer emits itself is kept.
func TestRenderBoundaryDropsControlSequences(t *testing.T) {
	th := theme(t)
	evil := "model\x1b]0;pwned\x07\x1b[2J\x1b[31mred\x1b[0m\u009b"
	tb := NewTable(th, 120, 10)
	tb.SetRows([]Node{
		{Kind: NodeHead, ID: "HEAD\x1b[2J"},
		{Kind: NodeRow, ID: "a", Cells: []Cell{{Text: evil}, {Text: "ok\x07"}}, Detail: "note\x1b]0;x\x07"},
		{Kind: NodeNote, ID: "n", Detail: evil},
		{Kind: NodeAction, ID: "act", Cells: []Cell{{Text: evil}}, Detail: evil},
	})
	out := tb.View()
	for _, bad := range []string{"]0;pwned", "pwned\x07", "\x07", "\u009b"} {
		if strings.Contains(out, bad) {
			t.Errorf("a table row kept %q: %q", bad, out)
		}
	}
	// SGR colour the renderer applies itself is still there
	if !strings.Contains(out, "\x1b[") || !strings.Contains(out, "m") {
		t.Errorf("the table lost its colour styling")
	}
	// and a dialog
	box := strings.Join(Dialog(th, 60, true, Box{Title: evil, Body: []string{evil}, Footer: evil}), "\n")
	for _, bad := range []string{"]0;pwned", "\x07", "\u009b"} {
		if strings.Contains(box, bad) {
			t.Errorf("a dialog kept %q: %q", bad, box)
		}
	}
	// the sanitiser leaves plain text and SGR alone
	if got := sanitize("plain text"); got != "plain text" {
		t.Errorf("sanitize(plain) = %q", got)
	}
	styled := th.Err.Render("red")
	if got := sanitize(styled); got != styled {
		t.Errorf("sanitize changed a styled line: %q, want %q", got, styled)
	}
}

// TestSanitizeRefusesMalformedSequences covers the shapes a terminal might
// act on even though the sequence is not the SGR the renderer emits: an SGR
// with a non-parameter byte inside it, an escape that is never terminated,
// and bytes that are not valid UTF-8. Every one is dropped whole.
func TestSanitizeRefusesMalformedSequences(t *testing.T) {
	cases := map[string]string{
		"\x1b[31;1mok\x1b[0m": "\x1b[31;1mok\x1b[0m", // plain SGR survives
		"\x1b[31?mok":         "\x1b[31?mok",         // ? is an SGR parameter too
		"\x1b[31\x01mok":      "ok",                  // a control byte inside the parameters drops the whole sequence
		"\x1b[2J\x1b[Hok":     "ok",                  // erase and cursor position are dropped
		"\x1b]0;title\x07ok":  "ok",                  // OSC title
		"\x1b]0;title":        "",                    // unterminated OSC
		"\x1b[31":             "",                    // unterminated CSI
		"a\x1b(Bb":            "ab",                  // charset selection
		"a\x1b7b":             "ab",                  // save cursor
		"a\xff\xfeb":          "ab",                  // bytes that are not UTF-8
		"a\x1b[31m\xff":       "a\x1b[31m",           // bad byte after valid styling: styling stays, byte goes
		"a\u009b31mb":         "a31mb",               // C1 CSI dropped; its bytes are plain text
	}
	for in, want := range cases {
		got := sanitize(in)
		if got != want {
			t.Errorf("sanitize(%q) = %q, want %q", in, got, want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("sanitize(%q) emitted invalid UTF-8: %q", in, got)
		}
	}
}

// TestComfortableSpacingGivesTextRoom: on a spaced theme the sidebar puts a
// blank row between tabs and a table puts a blank row between entries, so
// the screen reads as separate things instead of a dense block.
func TestComfortableSpacingGivesTextRoom(t *testing.T) {
	th := theme(t)
	th.Spaced = true
	l := Mount(120, 30, 4)
	tabs := []Tab{{Label: "Home"}, {Label: "Plan"}, {Label: "Providers"}, {Label: "Settings"}}
	rows := Tabs(th, l, tabs, 0, th.Accent)
	blank := 0
	for _, r := range rows {
		if r == "" {
			blank++
		}
	}
	// one leading blank, plus one between each pair of tabs
	if want := 1 + len(tabs) - 1; blank != want {
		t.Errorf("spaced sidebar has %d blank rows, want %d: %q", blank, want, strip(strings.Join(rows, "|")))
	}
	tb := NewTable(th, 80, 12)
	tb.SetRows(plan("a", "b", "c"))
	out := tb.View()
	if !strings.Contains(out, "a") || !strings.Contains(out, "\n\n") {
		t.Errorf("spaced table has no blank row between entries:\n%s", strip(out))
	}
	// compact keeps rows adjacent
	th.Spaced = false
	compact := Tabs(th, l, tabs, 0, th.Accent)
	for _, r := range compact[1:] {
		if r == "" {
			t.Errorf("compact sidebar has a blank row: %q", compact)
		}
	}
}
