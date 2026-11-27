// Package ui holds the screens of the MCOS text UI (Bubble Tea models).
//
// They run on the Linux console (TERM=linux, the kernel's VGA font): only
// characters of code page 437 (plain box drawing, no rounded corners), the 16
// ANSI colours, and every state (selected row, focused button) is also shown
// by reverse video or text, not by colour alone.
package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// Fallback screen size until the terminal reports its size.
const (
	defaultWidth  = 80
	defaultHeight = 24
)

var (
	backtitleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.BrightWhite).Background(lipgloss.Blue).Padding(0, 1)
	helpStyle      = lipgloss.NewStyle().Foreground(lipgloss.White).Padding(0, 1)
	boxStyle       = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Cyan).Padding(1, 2)
	warnBoxStyle   = boxStyle.BorderForeground(lipgloss.BrightRed)
	titleStyle     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.BrightCyan)
	dangerStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.BrightRed)
	noticeStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.BrightYellow)
	dimStyle       = lipgloss.NewStyle().Foreground(lipgloss.White)
	selectedStyle  = lipgloss.NewStyle().Reverse(true).Bold(true)
	buttonStyle    = lipgloss.NewStyle().Padding(0, 1)
	focusedButton  = buttonStyle.Reverse(true).Bold(true)
)

// Header is the top bar: the title on the left, the version on the right.
type Header struct {
	Title   string
	Version string
}

// render fills a bar of width cells (the version is dropped if both don't fit).
func (h Header) render(width int) string {
	inner := width - 2 // padding of backtitleStyle
	text := truncate(h.Title, inner)
	if h.Version != "" {
		right := "Version " + h.Version
		if gap := inner - lipgloss.Width(h.Title) - lipgloss.Width(right); gap >= 2 {
			text = h.Title + strings.Repeat(" ", gap) + right
		}
	}
	return backtitleStyle.Width(width).Render(text)
}

// screen lays out a full screen: the header bar on top, the help line at the
// bottom, and box centred in between.
func screen(width, height int, header Header, box, help string) string {
	if width <= 0 {
		width = defaultWidth
	}
	if height <= 0 {
		height = defaultHeight
	}
	top := header.render(width)
	bottom := helpStyle.Width(width).Render(truncate(help, width-2))
	middle := lipgloss.Place(width, max(height-2, 1), lipgloss.Center, lipgloss.Center, box)
	return lipgloss.JoinVertical(lipgloss.Left, top, middle, bottom)
}

// buttons renders "< Yes >  < No >" with the focused one in reverse video.
func buttons(labels []string, focus int) string {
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

// truncate shortens s to at most n cells, ending in "..." when cut.
func truncate(s string, n int) string {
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

// pad right-pads s with spaces to n cells.
func pad(s string, n int) string {
	if w := lipgloss.Width(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}
