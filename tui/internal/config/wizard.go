package config

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"mcos/tui/internal/system"
	"mcos/tui/internal/theme"
)

// FirstbootPages are the pages of the first boot, in order: the keyboard
// first, so everything after it is typed with the right layout; the network
// before the NTP server, which is checked through it.
func FirstbootPages() []Page {
	return []Page{
		NewKeyboardPage(),
		NewLanguagePage(),
		NewTimezonePage(),
		NewHostnamePage(),
		NewNetworkPage(),
		NewNTPPage(),
		NewUserPage(),
	}
}

// Wizard shows pages one after another, then a summary. Enter on the
// summary marks the first boot as done.
type Wizard struct {
	h      system.Host
	header theme.Header
	osName string
	pages  []Page
	cur    int // len(pages): the summary

	width, height int
	err           error
	finishing     bool
	finished      bool
}

// NewWizard loads the pages.
func NewWizard(h system.Host, header theme.Header, osName string, pages []Page) *Wizard {
	for _, p := range pages {
		p.Load(h)
	}
	return &Wizard{h: h, header: header, osName: osName, pages: pages}
}

// Finished tells whether the user went through to the end.
func (w *Wizard) Finished() bool { return w.finished }

type finishedMsg struct{ err error }

func (w *Wizard) Init() tea.Cmd { return w.enter() }

// enter tells the current page that it is shown (Enterer).
func (w *Wizard) enter() tea.Cmd {
	if w.cur < len(w.pages) {
		if e, ok := w.pages[w.cur].(Enterer); ok {
			return e.Enter()
		}
	}
	return nil
}

func (w *Wizard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		w.width, w.height = msg.Width, msg.Height
		return w, nil
	case DoneMsg:
		if w.cur < len(w.pages) {
			w.cur++
		}
		return w, w.enter()
	case BackMsg:
		if w.cur > 0 {
			w.cur--
		}
		return w, w.enter()
	case finishedMsg:
		w.finishing, w.err = false, msg.err
		if msg.err == nil {
			w.finished = true
			return w, tea.Quit
		}
		return w, nil
	}
	if w.cur == len(w.pages) {
		if k, ok := msg.(tea.KeyPressMsg); ok && !w.finishing {
			switch k.String() {
			case "enter":
				w.finishing = true
				h := w.h
				return w, func() tea.Msg { return finishedMsg{system.MarkFirstbootDone(h)} }
			case "esc":
				w.cur--
				return w, w.enter()
			}
		}
		return w, nil
	}
	var cmd tea.Cmd
	w.pages[w.cur], cmd = w.pages[w.cur].Update(msg)
	return w, cmd
}

func (w *Wizard) size() (int, int) {
	width, height := w.width, w.height
	if width <= 0 {
		width = theme.DefaultWidth
	}
	if height <= 0 {
		height = theme.DefaultHeight
	}
	return width, height
}

func (w *Wizard) View() tea.View {
	width, height := w.size()
	// box: border 2 + padding 4 columns, border 2 + padding 2 lines; bars 2
	inner := min(width-8, 72)
	innerH := height - 2 - 4
	var title, content, help string
	if w.cur < len(w.pages) {
		p := w.pages[w.cur]
		title = fmt.Sprintf("Step %d of %d: %s", w.cur+1, len(w.pages), p.Title())
		content = p.View(inner, innerH-2)
		help = p.Help()
	} else {
		title = "Setup complete"
		content = w.summary(inner)
		help = "Enter continue to the login prompt   Esc back"
	}
	body := lipgloss.NewStyle().Width(inner).Render(theme.Dim.Render(title) + "\n\n" + content)
	v := tea.NewView(theme.Screen(width, height, w.header, theme.Box.Render(body), help))
	v.AltScreen = true
	return v
}

func (w *Wizard) summary(width int) string {
	out := []string{theme.Title.Render(w.osName + " is set up."), ""}
	var lines []Line
	for _, p := range w.pages {
		lines = append(lines, p.Summary()...)
	}
	wl := 0
	for _, l := range lines {
		wl = max(wl, lipgloss.Width(l.Label))
	}
	for _, l := range lines {
		out = append(out, theme.Truncate(theme.Pad(l.Label+":", wl+1)+"  "+l.Value, width))
	}
	out = append(out, "")
	switch {
	case w.finishing:
		out = append(out, theme.Dim.Render("Finishing..."))
	case w.err != nil:
		out = append(out, errorLine(w.err, width))
	default:
		out = append(out, "Press Enter to continue to the login prompt.")
	}
	return strings.Join(out, "\n")
}
