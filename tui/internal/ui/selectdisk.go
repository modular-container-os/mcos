// Package ui holds the screens of mcos-tui, the installer's text UI.
package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"mcos/tui/internal/disks"
	"mcos/tui/internal/theme"
)

// Action is how the disk selection ended.
type Action int

const (
	None    Action = iota // aborted or failed
	Install               // a disk was chosen and confirmed
	Reboot                // the user wants to leave the installer and reboot
)

// Lister returns the disks to offer.
type Lister func() ([]disks.Disk, error)

type view int

const (
	listView    view = iota // the disk list
	confirmView             // "ALL DATA on ... will be erased"
	rebootView              // "Leave the installer and reboot?"
)

// Button indexes of the Yes/No prompts.
const (
	yesButton = 0
	noButton  = 1
)

// SelectDisk asks for the target disk and confirms that it gets erased.
type SelectDisk struct {
	header theme.Header
	osName string
	list   Lister

	disks  []disks.Disk
	err    error
	cursor int

	view  view
	focus int // focused button in confirmView and rebootView

	width, height int

	action Action
	chosen string
}

// NewSelectDisk loads the disks with list; header is the top bar, osName goes
// into the questions ("Install <osName> on which disk?").
func NewSelectDisk(header theme.Header, osName string, list Lister) *SelectDisk {
	m := &SelectDisk{header: header, osName: osName, list: list}
	m.reload()
	return m
}

// Result is how the selection ended and, for Install, the chosen disk.
func (m *SelectDisk) Result() (Action, string) {
	return m.action, m.chosen
}

func (m *SelectDisk) reload() {
	selected := ""
	if m.cursor < len(m.disks) {
		selected = m.disks[m.cursor].Path
	}
	m.disks, m.err = m.list()
	m.cursor = 0
	for i, d := range m.disks {
		if d.Path == selected {
			m.cursor = i
		}
	}
}

func (m *SelectDisk) Init() tea.Cmd { return nil }

func (m *SelectDisk) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		switch m.view {
		case listView:
			return m.updateList(msg.String())
		case confirmView, rebootView:
			return m.updatePrompt(msg.String())
		}
	}
	return m, nil
}

func (m *SelectDisk) updateList(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.disks)-1 {
			m.cursor++
		}
	case "home":
		m.cursor = 0
	case "end":
		m.cursor = max(len(m.disks)-1, 0)
	case "r":
		m.reload()
	case "enter":
		if len(m.disks) > 0 {
			m.view, m.focus = confirmView, noButton
		}
	case "esc", "q", "ctrl+c":
		m.view, m.focus = rebootView, noButton
	}
	return m, nil
}

// updatePrompt handles the Yes/No prompts. There is no "y" shortcut: Yes needs
// a deliberate move of the focus.
func (m *SelectDisk) updatePrompt(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "left", "right", "tab", "shift+tab", "h", "l":
		m.focus = 1 - m.focus
	case "esc", "n", "ctrl+c":
		m.view = listView
	case "enter", "space":
		if m.focus == noButton {
			m.view = listView
			return m, nil
		}
		if m.view == confirmView {
			m.action, m.chosen = Install, m.disks[m.cursor].Path
		} else {
			m.action = Reboot
		}
		return m, tea.Quit
	}
	return m, nil
}

func (m *SelectDisk) View() tea.View {
	var box, help string
	switch m.view {
	case listView:
		box = m.listBox()
		if len(m.disks) == 0 {
			help = "r rescan   Esc leave installer"
		} else {
			help = "↑/↓ select   Enter install on this disk   r rescan   Esc leave installer"
		}
	case confirmView:
		box = m.confirmBox()
		help = "←/→ Tab choose   Enter confirm   Esc back"
	case rebootView:
		box = theme.Box.Render(lipgloss.JoinVertical(lipgloss.Center,
			theme.Title.Render("Leave the installer and reboot?"), "",
			theme.Buttons([]string{"Yes", "No"}, m.focus)))
		help = "←/→ Tab choose   Enter confirm   Esc back"
	}
	v := tea.NewView(theme.Screen(m.width, m.height, m.header, box, help))
	v.AltScreen = true
	return v
}

func (m *SelectDisk) maxBoxWidth() int {
	w := m.width
	if w <= 0 {
		w = theme.DefaultWidth
	}
	// border and padding of theme.Box
	return max(w-2-4-2, 20)
}

func (m *SelectDisk) listBox() string {
	title := theme.Title.Render(fmt.Sprintf("Install %s on which disk?", m.osName))
	if m.err != nil {
		return theme.WarnBox.Render(lipgloss.JoinVertical(lipgloss.Left, title, "",
			theme.Danger.Render("Could not list the disks:"), theme.Truncate(m.err.Error(), m.maxBoxWidth()),
			"", theme.Dim.Render("Press r to try again.")))
	}
	if len(m.disks) == 0 {
		return theme.WarnBox.Render(lipgloss.JoinVertical(lipgloss.Left, title, "",
			theme.Danger.Render("No disk found to install on."), "",
			theme.Dim.Render("Attach a disk and press r to rescan.")))
	}

	// Columns: path, size, model, transport, [tag]
	var wPath, wSize, wTran, wTag int
	for _, d := range m.disks {
		wPath = max(wPath, lipgloss.Width(d.Path))
		wSize = max(wSize, lipgloss.Width(disks.HumanSize(d.Size)))
		wTran = max(wTran, lipgloss.Width(d.Tran))
		wTag = max(wTag, lipgloss.Width(d.Tag())+2)
	}
	gaps := 2 + 4*2 // marker + column gaps
	wModel := m.maxBoxWidth() - gaps - wPath - wSize - wTran - wTag
	wModel = min(max(wModel, 8), 32)
	maxModel := 0
	for _, d := range m.disks {
		maxModel = max(maxModel, lipgloss.Width(d.Name()))
	}
	wModel = min(wModel, maxModel)

	rows := make([]string, len(m.disks))
	for i, d := range m.disks {
		marker := "  "
		if i == m.cursor {
			marker = "> "
		}
		row := marker + strings.Join([]string{
			theme.Pad(d.Path, wPath),
			theme.Pad(disks.HumanSize(d.Size), wSize),
			theme.Pad(theme.Truncate(d.Name(), wModel), wModel),
			theme.Pad(d.Tran, wTran),
			theme.Pad("["+d.Tag()+"]", wTag),
		}, "  ")
		if i == m.cursor {
			row = theme.Selected.Render(row)
		} else if d.State() == disks.Installed {
			row = theme.Notice.Render(row)
		}
		rows[i] = row
	}
	note := theme.Dim.Render("The chosen disk will be erased completely.")
	return theme.Box.Render(lipgloss.JoinVertical(lipgloss.Left,
		append(append([]string{title, ""}, rows...), "", note)...))
}
