package shell

import (
	"strings"
	"testing"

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
