package config

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"mcos/tui/internal/theme"
)

// selectList is the list of a select field, drawn over the form (an
// overlay): ↑/↓, PgUp/PgDn, Home/End move, Enter chooses, Esc closes it
// without a change.
type selectList struct {
	items          []Item
	cursor, offset int
	// y is the line of the box in the form, set when it is first drawn
	// (placed), so the box doesn't move while scrolling
	y      int
	placed bool
}

// newSelectList opens a list with the cursor on value.
func newSelectList(items []Item, value string) *selectList {
	s := &selectList{items: items}
	for i, it := range items {
		if it.Value == value {
			s.cursor = i
		}
	}
	return s
}

// update handles a key: chosen is the entry taken with Enter, closed tells
// that the list is done (Enter or Esc).
func (s *selectList) update(msg tea.KeyPressMsg) (chosen *Item, closed bool) {
	last := len(s.items) - 1
	switch msg.String() {
	case "up":
		s.cursor = max(s.cursor-1, 0)
	case "down":
		s.cursor = min(s.cursor+1, last)
	case "pgup":
		s.cursor = max(s.cursor-8, 0)
	case "pgdown":
		s.cursor = min(s.cursor+8, last)
	case "home":
		s.cursor = 0
	case "end":
		s.cursor = last
	case "enter":
		if s.cursor <= last {
			return &s.items[s.cursor], true
		}
		return nil, true
	case "esc":
		return nil, true
	}
	return nil, false
}

// view renders the box with rows entries (fewer if the list is shorter):
// the cursor's entry in reverse video with ">", ▲/▼ at the right end of the
// first/last row while there are more entries above/below.
func (s *selectList) view(rows int) string {
	rows = max(min(rows, len(s.items)), 1)
	s.offset = scrollOffset(s.cursor, s.offset, rows, len(s.items))
	wValue, wLabel := 0, 0
	for _, it := range s.items {
		wValue = max(wValue, lipgloss.Width(it.Value))
		if it.Label != "" && it.Label != it.Value {
			wLabel = max(wLabel, lipgloss.Width(it.Label)+2)
		}
	}
	width := 2 + wValue + wLabel
	var out []string
	for i := s.offset; i < s.offset+rows && i < len(s.items); i++ {
		mark := "  "
		switch {
		case i == s.offset && s.offset > 0:
			mark = " ▲"
		case i == s.offset+rows-1 && i < len(s.items)-1:
			mark = " ▼"
		}
		out = append(out, itemRow(s.items[i], wValue, width, i == s.cursor)+mark)
	}
	return theme.Overlay.Render(strings.Join(out, "\n"))
}

// overlay draws the layers over base, one over the other, with their top
// left corner at cell x, line y, moved in so that they fit; the result has
// the size of base.
func overlay(base string, x, y int, layers ...string) string {
	w, h := lipgloss.Width(base), lipgloss.Height(base)
	ls := []*lipgloss.Layer{lipgloss.NewLayer(base)}
	for i, top := range layers {
		lx := max(min(x, w-lipgloss.Width(top)), 0)
		ly := max(min(y, h-lipgloss.Height(top)), 0)
		ls = append(ls, lipgloss.NewLayer(top).X(lx).Y(ly).Z(i+1))
	}
	c := lipgloss.NewCanvas(w, h)
	c.Compose(lipgloss.NewCompositor(ls...))
	return c.Render()
}
