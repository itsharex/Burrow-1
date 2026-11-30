package terminalpane

import (
	"math"
	"unsafe"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/zeroy1024/Burrow/internal/locales"
)

var defaultBindings = terminal.DefaultKeybinds()

func (t *Terminal) shortcut(e ui.InputEvent, s ui.Services) bool {
	for _, b := range defaultBindings {
		if b.Mods != e.Mods || b.Key != e.Key {
			continue
		}
		performed := t.perform(b.Action, b.Performable, s)
		return performed || !b.Performable
	}
	return false
}
func (t *Terminal) perform(action terminal.Action, performable bool, s ui.Services) bool {
	switch action {
	case terminal.ActionCopy:
		text := t.g.selected()
		if text == "" {
			return false
		}
		s.WriteClipboard(text)
		if performable {
			t.g.setTerm(t.g.term, 21, nil)
			t.revision++
		}
	case terminal.ActionPaste:
		text := s.ReadClipboard()
		if text == "" {
			return false
		}
		t.typeBytes(t.g.pasteBytes(text))
	case terminal.ActionSelectAll:
		return t.command(s, "selectAll")
	case terminal.ActionResetFontSize, terminal.ActionIncreaseFontSize, terminal.ActionDecreaseFontSize:
		t.zoom(action)
	case terminal.ActionClearScreen:
		if t.g.alternate() {
			return false
		}
		var ready bool
		if err := nativeError(t.g.getTerm(t.g.term, 38, unsafe.Pointer(&ready))); err != nil {
			t.report(err)
			return false
		}
		if ready {
			t.clearLocal()
		} else {
			t.clearPending = true
		}
	case terminal.ActionScrollPageUp, terminal.ActionScrollPageDown, terminal.ActionScrollToTop, terminal.ActionScrollToBottom:
		if t.g.alternate() {
			return false
		}
		bar, err := t.g.scrollbar()
		if err != nil {
			t.report(err)
			return false
		}
		delta := float64(max(1, t.g.rows-1))
		switch action {
		case terminal.ActionScrollPageUp:
			delta = -delta
		case terminal.ActionScrollToTop:
			delta = math.Inf(-1)
		case terminal.ActionScrollToBottom:
			delta = math.Inf(1)
		}
		t.scrollTo(t.position(bar) + delta)
	default:
		return false
	}
	return true
}
func (t *Terminal) zoom(action terminal.Action) {
	size := t.font.Size
	switch action {
	case terminal.ActionIncreaseFontSize:
		size++
	case terminal.ActionDecreaseFontSize:
		size = max(1, size-1)
	default:
		size = t.opts.Font.Size
	}
	base := t.opts.Font
	base.Size = size
	t.font, t.requestedHeight = face(base)
	t.layout = Layout{}
	t.revision++
}

func (t *Terminal) menu(m *ui.Menu, s ui.Services) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.g.tracking() {
		return
	}
	for _, entry := range []struct {
		label    string
		action   terminal.Action
		disabled bool
	}{
		{locales.CommonCopy(), terminal.ActionCopy, t.g.selected() == ""},
		{locales.CommonPaste(), terminal.ActionPaste, false},
		{locales.CommonSelectAll(), terminal.ActionSelectAll, false},
		{locales.TerminalClearScreen(), terminal.ActionClearScreen, t.g.alternate()},
	} {
		item := m.Item(entry.label).Disabled(entry.disabled)
		for _, binding := range defaultBindings {
			if binding.Action == entry.action {
				item.Shortcut(binding.Mods, binding.Key)
				break
			}
		}
		if item.Chosen() {
			t.perform(entry.action, false, s)
		}
	}
}
