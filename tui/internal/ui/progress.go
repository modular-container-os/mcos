package ui

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"mcos/tui/internal/theme"
)

// ProgressAction is how the progress screen ended.
type ProgressAction int

const (
	ProgressNone ProgressAction = iota // aborted or failed
	RebootDone                         // installed: countdown ended or "Reboot now"
	RebootChosen                       // failed, the user chose "Reboot"
	ShellChosen                        // failed, the user chose "Shell"
	RetryChosen                        // failed, the user chose "Try again"
)

// StepPrefix starts the lines of the log that name the current step.
const StepPrefix = "@step "

// Timing of the progress screen.
const (
	pollInterval   = 200 * time.Millisecond
	rebootDelay    = 10 * time.Second
	keptLogLines   = 50
	shownLogLines  = 10
	failFixedLines = 12 // lines of the failure screen besides the log
)

var spinnerFrames = []string{"|", "/", "-", `\`}

// Buttons of the failure screen.
var failButtons = []string{"Try again", "Reboot", "Shell"}

const (
	retryButton = iota
	rebootButton
	shellButton
)

type progressTick time.Time

// Progress shows the install that the installer script runs in the
// background: it follows the script's log and ends when the status file
// (the exit code of the install) appears. It doesn't run anything itself.
type Progress struct {
	header     theme.Header
	osName     string
	disk       string
	logPath    string
	statusPath string
	now        func() time.Time

	offset  int64  // read up to here in the log
	partial string // last log line without its newline yet
	step    string
	tail    []string // last log lines that aren't steps

	start    time.Time
	frame    int
	done     bool
	rc       int
	deadline time.Time // of the reboot countdown
	focus    int

	width, height int
	action        ProgressAction
}

// NewProgress follows the install on disk, whose output goes to logPath and
// whose exit code is written to statusPath at the end.
func NewProgress(header theme.Header, osName, disk, logPath, statusPath string) *Progress {
	return &Progress{
		header: header, osName: osName, disk: disk,
		logPath: logPath, statusPath: statusPath,
		now:  time.Now,
		step: "Starting",
	}
}

// Result is how the screen ended and, once the install has finished, its
// exit code.
func (m *Progress) Result() (ProgressAction, int) {
	return m.action, m.rc
}

func (m *Progress) Init() tea.Cmd {
	m.start = m.now()
	m.poll()
	return tea.Batch(tea.ClearScreen, tick())
}

func tick() tea.Cmd {
	return tea.Tick(pollInterval, func(t time.Time) tea.Msg { return progressTick(t) })
}

func (m *Progress) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case progressTick:
		m.frame++
		step, done := m.step, m.done
		if !m.done {
			m.poll()
		}
		if m.done && m.rc == 0 && !m.now().Before(m.deadline) {
			m.action = RebootDone
			return m, tea.Quit
		}
		if m.step != step || m.done != done {
			// Paint the whole screen again: messages that got onto the
			// console between the redraws (which only change what changed)
			// would stay otherwise.
			return m, tea.Batch(tea.ClearScreen, tick())
		}
		return m, tick()
	case tea.KeyPressMsg:
		return m.updateKey(msg.String())
	}
	return m, nil
}

// updateKey: while the install runs, keys do nothing (it can't be stopped
// halfway).
func (m *Progress) updateKey(key string) (tea.Model, tea.Cmd) {
	if !m.done {
		return m, nil
	}
	if m.rc == 0 {
		if key == "enter" || key == "space" {
			m.action = RebootDone
			return m, tea.Quit
		}
		return m, nil
	}
	switch key {
	case "left", "shift+tab", "h":
		m.focus = (m.focus + len(failButtons) - 1) % len(failButtons)
	case "right", "tab", "l":
		m.focus = (m.focus + 1) % len(failButtons)
	case "enter", "space":
		m.action = [...]ProgressAction{retryButton: RetryChosen, rebootButton: RebootChosen, shellButton: ShellChosen}[m.focus]
		return m, tea.Quit
	}
	return m, nil
}

// poll reads what is new in the log, and the status file. The script writes
// the status after the last log line, so the log is read after the status.
func (m *Progress) poll() {
	status, statusErr := os.ReadFile(m.statusPath)
	m.readLog()
	if statusErr != nil {
		return
	}
	rc, err := strconv.Atoi(strings.TrimSpace(string(status)))
	if err != nil {
		return // not written completely yet
	}
	if m.partial != "" {
		m.addLine(m.partial)
		m.partial = ""
	}
	m.done, m.rc = true, rc
	m.deadline = m.now().Add(rebootDelay)
}

func (m *Progress) readLog() {
	f, err := os.Open(m.logPath)
	if err != nil {
		return
	}
	defer f.Close()
	if _, err := f.Seek(m.offset, io.SeekStart); err != nil {
		return
	}
	data, err := io.ReadAll(f)
	if err != nil || len(data) == 0 {
		return
	}
	m.offset += int64(len(data))
	lines := strings.Split(m.partial+string(data), "\n")
	m.partial = lines[len(lines)-1]
	for _, l := range lines[:len(lines)-1] {
		m.addLine(l)
	}
}

func (m *Progress) addLine(l string) {
	l = cleanLine(l)
	if s, ok := strings.CutPrefix(l, StepPrefix); ok {
		m.step = strings.TrimSpace(s)
		return
	}
	if strings.TrimSpace(l) == "" {
		return
	}
	m.tail = append(m.tail, l)
	if len(m.tail) > keptLogLines {
		m.tail = m.tail[len(m.tail)-keptLogLines:]
	}
}

// cleanLine keeps what a terminal would show of a log line: the text after
// the last carriage return, tabs as spaces, no other control characters.
func cleanLine(l string) string {
	if i := strings.LastIndexByte(strings.TrimRight(l, "\r"), '\r'); i >= 0 {
		l = l[i+1:]
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case r < 0x20 || r == 0x7f:
			return -1
		}
		return r
	}, l)
}

func (m *Progress) View() tea.View {
	var box, help string
	switch {
	case !m.done:
		box = m.runningBox()
		help = "Please wait, the installation can't be stopped."
	case m.rc == 0:
		box = m.doneBox()
		help = "Enter reboot now"
	default:
		box = m.failedBox()
		help = "←/→ Tab choose   Enter confirm"
	}
	v := tea.NewView(theme.Screen(m.width, m.height, m.header, box, help))
	v.AltScreen = true
	return v
}

func (m *Progress) maxBoxWidth() int {
	w := m.width
	if w <= 0 {
		w = theme.DefaultWidth
	}
	return max(w-2-4-2, 20) // border and padding of theme.Box
}

func (m *Progress) runningBox() string {
	width := m.maxBoxWidth()
	spinner := spinnerFrames[m.frame%len(spinnerFrames)]
	elapsed := m.now().Sub(m.start).Truncate(time.Second)
	return theme.Box.Render(lipgloss.JoinVertical(lipgloss.Left,
		theme.Title.Render(theme.Truncate(fmt.Sprintf("Installing %s on %s", m.osName, m.disk), width)),
		"",
		theme.Truncate(spinner+" "+m.step+" ...", width),
		"",
		theme.Dim.Render(fmt.Sprintf("Elapsed time %d:%02d", int(elapsed.Minutes()), int(elapsed.Seconds())%60)),
	))
}

func (m *Progress) doneBox() string {
	width := m.maxBoxWidth()
	left := max(m.deadline.Sub(m.now()), 0)
	secs := int((left + time.Second - 1) / time.Second)
	text := lipgloss.JoinVertical(lipgloss.Left,
		theme.Title.Render("Installation complete"),
		"",
		theme.Truncate(fmt.Sprintf("%s was installed on %s.", m.osName, m.disk), width),
		fmt.Sprintf("Rebooting in %d s ...", secs),
		"",
	)
	row := lipgloss.PlaceHorizontal(lipgloss.Width(text), lipgloss.Center, theme.Buttons([]string{"Reboot now"}, 0))
	return theme.Box.Render(lipgloss.JoinVertical(lipgloss.Left, text, row))
}

func (m *Progress) failedBox() string {
	width := m.maxBoxWidth()
	height := m.height
	if height <= 0 {
		height = theme.DefaultHeight
	}
	n := min(shownLogLines, max(height-failFixedLines, 3), len(m.tail))
	lines := []string{
		theme.Danger.Render(theme.Truncate(fmt.Sprintf("Installation on %s failed (exit code %d).", m.disk, m.rc), width)),
		"",
	}
	for _, l := range m.tail[len(m.tail)-n:] {
		lines = append(lines, theme.Dim.Render(theme.Truncate(l, width)))
	}
	if n == 0 {
		lines = append(lines, theme.Dim.Render("(no output)"))
	}
	lines = append(lines, "")
	text := lipgloss.JoinVertical(lipgloss.Left, lines...)
	row := lipgloss.PlaceHorizontal(max(lipgloss.Width(text), 40), lipgloss.Center, theme.Buttons(failButtons, m.focus))
	return theme.WarnBox.Render(lipgloss.JoinVertical(lipgloss.Left, text, row))
}
