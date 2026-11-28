package config

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"mcos/tui/internal/theme"
)

// Item is an entry of a picker.
type Item struct {
	Value    string // what is applied, e.g. "de-nodeadkeys"
	Label    string // what is shown next to it, e.g. "German, no dead keys"
	Keywords string // also searched, not shown (e.g. "German Germany")
}

// picker is a list with type-to-search: without a search it shows the
// curated items, with one the matches among all items.
type picker struct {
	curated []Item
	all     []Item
	search  textinput.Model
	cursor  int
	offset  int
}

func newPicker(curated, all []Item) picker {
	p := picker{curated: curated, all: all, search: newInput("type to search all entries", 40)}
	p.search.Focus()
	return p
}

// visible are the items shown for the current search.
func (p *picker) visible() []Item {
	q := strings.ToLower(strings.TrimSpace(p.search.Value()))
	if q == "" {
		if len(p.curated) > 0 {
			return p.curated
		}
		return p.all
	}
	seen := map[string]bool{}
	var out []Item
	for _, list := range [][]Item{p.curated, p.all} {
		for _, it := range list {
			if seen[it.Value] {
				continue
			}
			if strings.Contains(strings.ToLower(it.Value+"\x00"+it.Label+"\x00"+it.Keywords), q) {
				seen[it.Value] = true
				out = append(out, it)
			}
		}
	}
	return out
}

// selected is the item under the cursor.
func (p *picker) selected() (Item, bool) {
	v := p.visible()
	if p.cursor < len(v) {
		return v[p.cursor], true
	}
	return Item{}, false
}

// selectValue moves the cursor to value (in the unfiltered list).
func (p *picker) selectValue(value string) {
	for i, it := range p.visible() {
		if it.Value == value {
			p.cursor = i
			return
		}
	}
}

// update handles navigation keys; everything else edits the search.
func (p *picker) update(msg tea.KeyPressMsg) tea.Cmd {
	n := len(p.visible())
	switch msg.String() {
	case "up":
		p.cursor = max(p.cursor-1, 0)
	case "down":
		p.cursor = min(p.cursor+1, max(n-1, 0))
	case "pgup":
		p.cursor = max(p.cursor-10, 0)
	case "pgdown":
		p.cursor = min(p.cursor+10, max(n-1, 0))
	default:
		before := p.search.Value()
		var cmd tea.Cmd
		p.search, cmd = p.search.Update(msg)
		if p.search.Value() != before {
			p.cursor, p.offset = 0, 0
		}
		return cmd
	}
	return nil
}

// maxRows caps the list on large screens.
const maxRows = 14

// listRows is the number of list rows for a content area of the given
// height: search, blank, rows, blank, count, and a line for an error.
func listRows(height int) int {
	return min(max(height-5, 3), maxRows)
}

// scrollOffset is the first of n entries to show in rows lines, so that the
// cursor is visible and the window moves as little as possible.
func scrollOffset(cursor, offset, rows, n int) int {
	if cursor < offset {
		offset = cursor
	}
	if cursor >= offset+rows {
		offset = cursor - rows + 1
	}
	return max(min(offset, n-rows), 0)
}

// itemRow renders an entry: the value in a column of wValue cells, the label
// next to it, padded to width; the cursor's row in reverse video with a ">".
func itemRow(it Item, wValue, width int, current bool) string {
	row := theme.Pad(theme.Truncate(it.Value, wValue), wValue)
	if it.Label != "" && it.Label != it.Value {
		row += "  " + it.Label
	}
	row = theme.Pad(theme.Truncate(row, width-2), width-2)
	if current {
		return theme.Selected.Render("> " + row)
	}
	return "  " + row
}

// view renders the search line, exactly rows entries (empty lines below the
// last one, so the box keeps its size while searching), a blank line and the
// count line.
func (p *picker) view(width, rows int) string {
	v := p.visible()
	p.offset = scrollOffset(p.cursor, p.offset, rows, len(v))
	p.search.SetWidth(max(width-12, 10))
	out := []string{"Search: " + p.search.View(), ""}

	wValue := 0
	for _, it := range v {
		wValue = max(wValue, len(it.Value))
	}
	wValue = min(wValue, width/2)
	for i := p.offset; i < p.offset+rows; i++ {
		if i >= len(v) {
			out = append(out, "")
			continue
		}
		out = append(out, itemRow(v[i], wValue, width, i == p.cursor))
	}

	searching := strings.TrimSpace(p.search.Value()) != ""
	var count string
	switch {
	case len(v) == 0:
		count = "no match"
	case searching:
		count = fmt.Sprintf("%d of %d matches", p.cursor+1, len(v))
	default:
		count = fmt.Sprintf("%d of %d", p.cursor+1, len(v))
		if len(p.all) > len(v) {
			count += fmt.Sprintf(", type to search all %d entries", len(p.all))
		}
	}
	return strings.Join(append(out, "", theme.Dim.Render("  "+count)), "\n")
}
