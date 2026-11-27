// Package config holds the settings pages of mcos-config. Each page loads
// its values, lets the user change them and applies them; the first boot
// shows all pages in order (Wizard), the admin mode will show them one at
// a time.
package config

import (
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"mcos/tui/internal/system"
	"mcos/tui/internal/theme"
)

// Page is one settings page.
type Page interface {
	Title() string
	// Load fills the page with its defaults (later: the current settings).
	Load(h system.Host)
	// Update handles a message. A page sends DoneMsg once its settings are
	// applied, BackMsg to go to the previous page.
	Update(msg tea.Msg) (Page, tea.Cmd)
	// View is the page's content (without its title, which the wizard
	// shows) for an area of the given size.
	View(width, height int) string
	// Footer is the bottom row of the box: the page's buttons at the left,
	// a short status to the right of them.
	Footer(width int) string
	Help() string
	// Summary lines ("Label: value") for the final screen.
	Summary() []Line
}

// Line is a line of the summary.
type Line struct{ Label, Value string }

// DoneMsg: the page's settings are applied.
type DoneMsg struct{}

// BackMsg: go to the previous page.
type BackMsg struct{}

func done() tea.Msg { return DoneMsg{} }
func back() tea.Msg { return BackMsg{} }

// appliedMsg carries the result of a page's apply command.
type appliedMsg struct {
	err  error
	data any
}

// applyCmd runs f off the UI loop and reports its result as appliedMsg.
func applyCmd(f func() (any, error)) tea.Cmd {
	return func() tea.Msg {
		data, err := f()
		return appliedMsg{err: err, data: data}
	}
}

// newInput is a text input in the look of the pages.
func newInput(placeholder string, limit int) textinput.Model {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = placeholder
	in.CharLimit = limit
	s := textinput.DefaultDarkStyles()
	s.Focused.Text = lipgloss.NewStyle()
	s.Blurred.Text = lipgloss.NewStyle()
	s.Focused.Placeholder = theme.Dim
	s.Blurred.Placeholder = theme.Dim
	in.SetStyles(s)
	return in
}

// field renders "label  [value]" with a marker on the focused one.
func field(label string, labelWidth int, in textinput.Model, focused bool, width int) string {
	marker := "  "
	l := theme.Pad(label, labelWidth)
	if focused {
		marker = "> "
		l = theme.Title.Render(l)
	}
	in.SetWidth(max(width-labelWidth-4, 8))
	return marker + l + " " + in.View()
}

// errorLine renders an error message (or nothing).
func errorLine(err error, width int) string {
	if err == nil {
		return ""
	}
	return theme.Danger.Render(theme.Truncate(err.Error(), width))
}

// button renders one button, reverse video when focused.
func button(label string, focused bool) string {
	focus := -1
	if focused {
		focus = 0
	}
	return theme.FlushButtons([]string{label}, focus)
}

// footer joins a page's buttons and a short status ("Applying...") to its
// right, cut to width.
func footer(width int, buttons, status string) string {
	room := width - lipgloss.Width(buttons) - 3
	if status == "" || room < 4 {
		return buttons
	}
	return buttons + "   " + theme.Dim.Render(theme.Truncate(status, room))
}

// applyLabel is the label of the button that applies a page and goes on.
const applyLabel = "Apply and continue"

// Enterer is a page that does something when the wizard shows it (again).
type Enterer interface {
	Enter() tea.Cmd
}
