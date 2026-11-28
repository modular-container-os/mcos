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

// fixedHeight is a page whose box always has the full height.
type fixedHeight interface{ FixedHeight() bool }

// maxBodyHeight caps the box on large screens (the list pages at their
// longest).
const maxBodyHeight = 22

// frame is the width of the box's body for a screen (the same for all
// pages) and its maximal (the fixed pages': full) height. The box
// adds border and padding: 4 columns, 4 lines; the bars above and below it
// take 2 lines.
func frame(width, height int) (w, h int) {
	return min(width-6, 74), max(min(height-6, maxBodyHeight), 8)
}

func (w *Wizard) View() tea.View {
	width, height := w.size()
	bw, bh := frame(width, height)
	// The step line names the page; the pages don't repeat it
	var title, content, foot, help string
	if w.cur < len(w.pages) {
		p := w.pages[w.cur]
		title = theme.Dim.Render(fmt.Sprintf("Step %d of %d: ", w.cur+1, len(w.pages))) + theme.Title.Render(p.Title())
		content = p.View(bw-2, bh-4)
		foot = p.Footer(bw)
		help = p.Help()
	} else {
		title = theme.Title.Render("Setup complete")
		content = w.summary(bw - 2)
		foot = w.summaryFooter(bw)
		help = "Enter done, continue to the login prompt   Esc back"
	}
	// Text 1 cell further in than the button row: step line, blank, the
	// content, blank, the footer row. The box fits the content, at most
	// bh-4 lines of it; a page with a fixed height (the lists) gets exactly
	// that, so their boxes are the same size and don't change while
	// searching.
	lines := []string{" " + title, ""}
	cl := strings.Split(content, "\n")
	n := min(len(cl), bh-4)
	if w.cur < len(w.pages) {
		if f, ok := w.pages[w.cur].(fixedHeight); ok && f.FixedHeight() {
			n = bh - 4
		}
	}
	for i := range n {
		l := ""
		if i < len(cl) {
			l = " " + cl[i]
		}
		lines = append(lines, l)
	}
	lines = append(lines, "", foot)
	body := lipgloss.NewStyle().Width(bw).Render(strings.Join(lines, "\n"))
	v := tea.NewView(theme.Screen(width, height, w.header, theme.FormBox.Render(body), help))
	v.AltScreen = true
	return v
}

// summaryFooter is the centred Done button (or what finishing is doing).
func (w *Wizard) summaryFooter(width int) string {
	if w.finishing {
		return lipgloss.PlaceHorizontal(width, lipgloss.Center, theme.Dim.Render("Finishing..."))
	}
	return lipgloss.PlaceHorizontal(width, lipgloss.Center, button("Done", true))
}

func (w *Wizard) summary(width int) string {
	out := []string{w.osName + " is set up.", ""}
	var lines []Line
	for _, p := range w.pages {
		lines = append(lines, p.Summary()...)
	}
	wl := 0
	for _, l := range lines {
		wl = max(wl, lipgloss.Width(l.Label))
	}
	for _, l := range lines {
		label := "" // a further line of the label above
		if l.Label != "" {
			label = l.Label + ":"
		}
		out = append(out, theme.Truncate(theme.Pad(label, wl+1)+"  "+l.Value, width))
	}
	if w.err != nil {
		out = append(out, "", errorLine(w.err, width))
	}
	return strings.Join(out, "\n")
}
