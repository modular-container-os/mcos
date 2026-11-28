// Package theme is the shared look of the MCOS text UIs (mcos-tui,
// mcos-config).
//
// They run on the Linux console (TERM=linux, the kernel's VGA font): only
// characters of code page 437 (plain box drawing, no rounded corners), the 16
// ANSI colours, and every state (selected row, focused button) is also shown
// by reverse video or text, not by colour alone.
package theme

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// Fallback screen size until the terminal reports its size.
const (
	DefaultWidth  = 80
	DefaultHeight = 24
)

// Styles of the boxes and texts in them.
var (
	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.BrightWhite).Background(lipgloss.Blue).Padding(0, 1)
	helpStyle   = lipgloss.NewStyle().Foreground(lipgloss.White).Padding(0, 1)
	Box         = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Cyan).Padding(1, 2)
	WarnBox     = Box.BorderForeground(lipgloss.BrightRed)
	// FormBox has room for a bottom button row 1 cell from the border
	// (mcos-config indents the text above it by one more)
	FormBox  = Box.Padding(1, 1)
	Title    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.BrightCyan)
	Danger   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.BrightRed)
	Notice   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.BrightYellow)
	Dim      = lipgloss.NewStyle().Foreground(lipgloss.White)
	Selected = lipgloss.NewStyle().Reverse(true).Bold(true)
	// Overlay is the box of a list drawn over a form (a select field's list)
	Overlay       = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.BrightWhite)
	buttonStyle   = lipgloss.NewStyle().Padding(0, 1)
	focusedButton = buttonStyle.Reverse(true).Bold(true)
	flushButton   = lipgloss.NewStyle()
	focusedFlush  = flushButton.Reverse(true).Bold(true)
)

// Header is the top bar: the title on the left, the version on the right.
type Header struct {
	Title   string
	Version string
}

// Render fills a bar of width cells (the version is dropped if both don't fit).
func (h Header) Render(width int) string {
	inner := width - 2 // padding of headerStyle
	text := Truncate(h.Title, inner)
	if h.Version != "" {
		right := "Version " + h.Version
		if gap := inner - lipgloss.Width(h.Title) - lipgloss.Width(right); gap >= 2 {
			text = h.Title + strings.Repeat(" ", gap) + right
		}
	}
	return headerStyle.Width(width).Render(text)
}

// Screen lays out a full screen: the header bar on top, the help line at the
// bottom, and box centred in between.
func Screen(width, height int, header Header, box, help string) string {
	if width <= 0 {
		width = DefaultWidth
	}
	if height <= 0 {
		height = DefaultHeight
	}
	top := header.Render(width)
	bottom := helpStyle.Width(width).Render(Truncate(help, width-2))
	middle := lipgloss.Place(width, max(height-2, 1), lipgloss.Center, lipgloss.Center, box)
	return lipgloss.JoinVertical(lipgloss.Left, top, middle, bottom)
}

// Buttons renders "< Yes >  < No >" with the focused one in reverse video.
func Buttons(labels []string, focus int) string {
	parts := make([]string, len(labels))
	for i, l := range labels {
		s := buttonStyle
		if i == focus {
			s = focusedButton
		}
		parts[i] = s.Render("< " + l + " >")
	}
	return strings.Join(parts, "   ")
}

// FlushButtons is Buttons without the padding around each button, so a
// row starts and ends flush with the text above it.
func FlushButtons(labels []string, focus int) string {
	parts := make([]string, len(labels))
	for i, l := range labels {
		s := flushButton
		if i == focus {
			s = focusedFlush
		}
		parts[i] = s.Render("< " + l + " >")
	}
	return strings.Join(parts, "   ")
}

// Truncate shortens s to at most n cells, ending in "..." when cut.
func Truncate(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= n {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+3 > n {
		r = r[:len(r)-1]
	}
	if n < 3 {
		return string(r)
	}
	return string(r) + "..."
}

// Pad right-pads s with spaces to n cells.
func Pad(s string, n int) string {
	if w := lipgloss.Width(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}
