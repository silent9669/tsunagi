package app

import (
	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// vimNav is the modal keyboard state shared by the picker and chain screens.
// Normal mode moves through rows; search mode edits the filter.
type vimNav struct {
	searching bool
	pendingG  bool
}

type vimAction int

const (
	vimNone vimAction = iota
	vimBack
	vimEscape
	vimQuit
	vimSearch
)

func keyRune(k tea.KeyPressMsg, r rune) bool {
	if k.Text != "" {
		return k.Text == string(r)
	}
	return k.Code == r
}

func ctrlRune(k tea.KeyPressMsg, r rune) bool {
	return k.Code == r && k.Mod&tea.ModCtrl != 0
}

// normalKey handles vim's row motions. The caller owns what back and quit
// mean on the screen; a choose command is already returned when enter/l hits
// a selectable row.
func (v *vimNav) normalKey(k tea.KeyPressMsg, list *tui.List) (tea.Cmd, vimAction) {
	if ctrlRune(k, 'c') {
		return nil, vimQuit
	}
	if v.pendingG {
		v.pendingG = false
		if keyRune(k, 'g') {
			list.Home()
			return nil, vimNone
		}
	}
	switch {
	case ctrlRune(k, 'd'):
		list.HalfPage(1)
	case ctrlRune(k, 'u'):
		list.HalfPage(-1)
	case ctrlRune(k, 'f'):
		list.Page(1)
	case ctrlRune(k, 'b'):
		list.Page(-1)
	case k.Code == tea.KeyUp || keyRune(k, 'k'):
		list.Move(-1)
	case k.Code == tea.KeyDown || keyRune(k, 'j'):
		list.Move(1)
	case k.Code == tea.KeyPgUp:
		list.Page(-1)
	case k.Code == tea.KeyPgDown:
		list.Page(1)
	case k.Code == tea.KeyHome:
		list.Home()
	case k.Code == tea.KeyEnd:
		list.End()
	case keyRune(k, 'G'):
		list.End()
	case keyRune(k, 'g'):
		v.pendingG = true
	case keyRune(k, 'h'):
		return nil, vimBack
	case keyRune(k, 'q'):
		return nil, vimQuit
	case keyRune(k, '/') || keyRune(k, 'i'):
		v.pendingG = false
		return nil, vimSearch
	case keyRune(k, 'l') || k.Code == tea.KeyEnter || k.Code == '\r':
		if cmd, ok := list.Choose(); ok {
			return cmd, vimNone
		}
	case k.Code == tea.KeyEscape:
		return nil, vimEscape
	}
	return nil, vimNone
}

// searchKey edits the filter while keeping row movement and paging live.
// Enter chooses the highlighted row; escape returns to normal mode with the
// query preserved.
func (v *vimNav) searchKey(k tea.KeyPressMsg, in *tui.Input, list *tui.List, rebuild func()) tea.Cmd {
	if ctrlRune(k, 'c') {
		return tea.Quit
	}
	switch {
	case k.Code == tea.KeyEscape:
		v.searching = false
		v.pendingG = false
		return nil
	case k.Code == tea.KeyEnter || k.Code == '\r':
		if cmd, ok := list.Choose(); ok {
			return cmd
		}
		return nil
	case k.Code == tea.KeyUp:
		list.Move(-1)
		return nil
	case k.Code == tea.KeyDown:
		list.Move(1)
		return nil
	case k.Code == tea.KeyPgUp || ctrlRune(k, 'b'):
		list.Page(-1)
		return nil
	case k.Code == tea.KeyPgDown || ctrlRune(k, 'f'):
		list.Page(1)
		return nil
	case ctrlRune(k, 'u'):
		list.HalfPage(-1)
		return nil
	case ctrlRune(k, 'd'):
		list.HalfPage(1)
		return nil
	}
	before := in.Value()
	nm, cmd := in.Update(k)
	*in = nm.(tui.Input)
	if in.Value() != before {
		rebuild()
	}
	return cmd
}

func (v *vimNav) startSearch() {
	v.searching = true
	v.pendingG = false
}
