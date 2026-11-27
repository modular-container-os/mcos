package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"mcos/tui/internal/disks"
	"mcos/tui/internal/theme"
)

// confirmFixedLines are the lines of the confirmation besides the partition
// list (texts, blank lines, border, padding, top and bottom bar).
const confirmFixedLines = 16

// confirmBox is the "ALL DATA on <disk> will be erased" prompt, with what is
// on the disk now.
func (m *SelectDisk) confirmBox() string {
	d := m.disks[m.cursor]
	width := m.maxBoxWidth()

	identity := []string{disks.HumanSize(d.Size), d.Name()}
	if d.Tran != "" {
		identity = append(identity, d.Tran)
	}
	if d.Serial != "" {
		identity = append(identity, "serial "+d.Serial)
	}

	lines := []string{
		theme.Danger.Render(fmt.Sprintf("ALL DATA on %s will be erased.", d.Path)),
		theme.Truncate(strings.Join(identity, ", "), width),
		"",
	}

	switch d.State() {
	case disks.Installed:
		what := m.osName + " is installed on this disk."
		if d.MCOSVersion != "" {
			what = fmt.Sprintf("%s %s is installed on this disk.", m.osName, d.MCOSVersion)
		}
		lines = append(lines, theme.Notice.Render(theme.Truncate(what, width)), "It will be replaced; its data and settings are lost.")
	case disks.HasData:
		lines = append(lines, theme.Notice.Render("This disk is not empty."))
	default:
		lines = append(lines, "The disk is empty.")
	}
	height := m.height
	if height <= 0 {
		height = theme.DefaultHeight
	}
	lines = append(lines, contentLines(d, width, max(height-confirmFixedLines, 3))...)

	lines = append(lines, "", theme.Title.Render(fmt.Sprintf("Install %s on this disk?", m.osName)), "")
	text := lipgloss.JoinVertical(lipgloss.Left, lines...)
	row := lipgloss.PlaceHorizontal(lipgloss.Width(text), lipgloss.Center, theme.Buttons([]string{"Yes", "No"}, m.focus))
	return theme.WarnBox.Render(lipgloss.JoinVertical(lipgloss.Left, text, row))
}

// contentLines lists the partitions (or the whole-disk file system) of d, in
// at most maxLines lines.
func contentLines(d disks.Disk, width, maxLines int) []string {
	if len(d.Partitions) == 0 {
		if d.FSType != "" {
			s := "  whole disk: " + d.FSType
			if d.Label != "" {
				s += " " + d.Label
			}
			return []string{theme.Dim.Render(theme.Truncate(s, width))}
		}
		if d.PTType != "" {
			return []string{theme.Dim.Render("  empty " + d.PTType + " partition table")}
		}
		return nil
	}

	var wPath, wSize, wFS int
	for _, p := range d.Partitions {
		wPath = max(wPath, lipgloss.Width(p.Path))
		wSize = max(wSize, lipgloss.Width(disks.HumanSize(p.Size)))
		wFS = max(wFS, lipgloss.Width(p.FSType))
	}
	var out []string
	for i, p := range d.Partitions {
		if i == maxLines-1 && len(d.Partitions) > maxLines {
			out = append(out, theme.Dim.Render(fmt.Sprintf("  ... and %d more", len(d.Partitions)-i)))
			break
		}
		var names []string
		for _, n := range []string{p.PartLabel, p.Label, p.PartType} {
			if n != "" && !contains(names, n) {
				names = append(names, n)
			}
		}
		s := "  " + strings.Join([]string{theme.Pad(p.Path, wPath), theme.Pad(disks.HumanSize(p.Size), wSize), theme.Pad(p.FSType, wFS), strings.Join(names, ", ")}, "  ")
		out = append(out, theme.Dim.Render(theme.Truncate(strings.TrimRight(s, " "), width)))
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
