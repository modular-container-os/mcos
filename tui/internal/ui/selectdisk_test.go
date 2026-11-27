package ui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"mcos/tui/internal/disks"
	"mcos/tui/internal/theme"
)

func fixture(t *testing.T, name string) Lister {
	t.Helper()
	return func() ([]disks.Disk, error) {
		data, err := os.ReadFile("../disks/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		all, err := disks.Parse(data, "MCOS")
		return disks.Candidates(all, []string{"/dev/sdb"}), err
	}
}

var lipglossWidth = lipgloss.Width

var keyCodes = map[string]rune{
	"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab,
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
}

// press sends keys ("enter", "down", or a single character) and returns the
// command of the last one.
func press(m *SelectDisk, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		var msg tea.KeyPressMsg
		if c, ok := keyCodes[k]; ok {
			msg = tea.KeyPressMsg{Code: c}
		} else {
			r := []rune(k)[0]
			msg = tea.KeyPressMsg{Code: r, Text: k}
		}
		_, cmd = m.Update(msg)
	}
	return cmd
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func newModel(t *testing.T, name string) *SelectDisk {
	m := NewSelectDisk(theme.Header{Title: "Modular Container OS installer", Version: "0.11.2"}, "Modular Container OS", fixture(t, name))
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 25})
	return m
}

func TestConfirmDefaultsToNo(t *testing.T) {
	m := newModel(t, "blank.json")
	if cmd := press(m, "enter"); cmd != nil {
		t.Fatal("Enter on the list must not quit")
	}
	if m.view != confirmView || m.focus != noButton {
		t.Fatalf("view %v focus %v, want confirm with No focused", m.view, m.focus)
	}
	// Enter on No: back to the list
	if cmd := press(m, "enter"); isQuit(cmd) || m.view != listView {
		t.Fatalf("Enter on No: view %v, want list", m.view)
	}
	if a, _ := m.Result(); a != None {
		t.Fatalf("action %v after No", a)
	}
}

func TestConfirmYesInstalls(t *testing.T) {
	m := newModel(t, "mixed.json")
	cmd := press(m, "down", "enter", "right", "enter")
	if !isQuit(cmd) {
		t.Fatal("Yes must quit")
	}
	a, disk := m.Result()
	if a != Install || disk != "/dev/nvme0n1" {
		t.Fatalf("result %v %q, want Install /dev/nvme0n1", a, disk)
	}
}

func TestNoYesShortcut(t *testing.T) {
	m := newModel(t, "blank.json")
	press(m, "enter", "y", "enter")
	if a, _ := m.Result(); a != None {
		t.Fatalf("'y' confirmed the erase (action %v)", a)
	}
}

func TestEscInConfirmGoesBack(t *testing.T) {
	m := newModel(t, "blank.json")
	press(m, "enter", "right", "esc")
	if m.view != listView {
		t.Fatalf("view %v, want list", m.view)
	}
}

func TestRebootPrompt(t *testing.T) {
	m := newModel(t, "blank.json")
	press(m, "esc")
	if m.view != rebootView || m.focus != noButton {
		t.Fatalf("view %v focus %v, want reboot prompt with No focused", m.view, m.focus)
	}
	press(m, "enter")
	if m.view != listView {
		t.Fatal("No in the reboot prompt must go back")
	}
	if cmd := press(m, "q", "tab", "enter"); !isQuit(cmd) {
		t.Fatal("Yes in the reboot prompt must quit")
	}
	if a, _ := m.Result(); a != Reboot {
		t.Fatalf("action %v, want Reboot", a)
	}
}

func TestNoDisks(t *testing.T) {
	m := NewSelectDisk(theme.Header{Title: "t"}, "Modular Container OS", func() ([]disks.Disk, error) { return nil, nil })
	if cmd := press(m, "enter"); cmd != nil || m.view != listView {
		t.Fatal("Enter without disks must do nothing")
	}
	if v := m.View().Content; !strings.Contains(v, "No disk found") {
		t.Fatalf("view lacks the no-disk message:\n%s", v)
	}
}

func TestRescanKeepsSelection(t *testing.T) {
	m := newModel(t, "mixed.json")
	press(m, "down", "down", "r")
	if got := m.disks[m.cursor].Path; got != "/dev/vdb" {
		t.Fatalf("selection after rescan %q, want /dev/vdb", got)
	}
}

func TestViews(t *testing.T) {
	m := newModel(t, "mixed.json")
	list := m.View().Content
	for _, want := range []string{"Install Modular Container OS on which disk?", "/dev/sda", "[MCOS 0.10.0]", "[3 partitions]", "[ext4]"} {
		if !strings.Contains(list, want) {
			t.Errorf("list view lacks %q:\n%s", want, list)
		}
	}
	if strings.Contains(list, "/dev/sdb") {
		t.Errorf("list view shows the excluded medium:\n%s", list)
	}
	press(m, "enter")
	confirm := m.View().Content
	for _, want := range []string{"ALL DATA on /dev/sda will be erased.", "Modular Container OS 0.10.0 is installed on this disk.", "MCOS-root", "< Yes >", "< No >"} {
		if !strings.Contains(confirm, want) {
			t.Errorf("confirm view lacks %q:\n%s", want, confirm)
		}
	}
	for _, v := range []string{list, confirm} {
		for i, line := range strings.Split(v, "\n") {
			if w := lipglossWidth(line); w > 80 {
				t.Errorf("line %d is %d cells wide (> 80): %q", i, w, line)
			}
		}
		if n := strings.Count(v, "\n") + 1; n > 25 {
			t.Errorf("view has %d lines (> 25)", n)
		}
	}
}

func TestConfirmFitsSmallScreen(t *testing.T) {
	m := newModel(t, "mixed.json")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	press(m, "enter")
	v := m.View().Content
	if n := strings.Count(v, "\n") + 1; n > 20 {
		t.Errorf("confirm view has %d lines on a 20-line screen:\n%s", n, v)
	}
	if !strings.Contains(v, "... and") {
		t.Errorf("confirm view on a small screen does not shorten the partition list:\n%s", v)
	}
}

func TestHeaderVersion(t *testing.T) {
	m := newModel(t, "blank.json")
	top := strings.SplitN(m.View().Content, "\n", 2)[0]
	if !strings.Contains(top, "Modular Container OS installer") || !strings.Contains(top, "Version 0.11.2") {
		t.Errorf("top bar lacks title or version: %q", top)
	}
	if w := lipglossWidth(top); w != 80 {
		t.Errorf("top bar is %d cells wide, want 80", w)
	}
	// Too narrow for both: the title stays, the version goes
	narrow := theme.Header{Title: "Modular Container OS installer", Version: "0.11.2"}.Render(40)
	if strings.Contains(narrow, "Version") || !strings.Contains(narrow, "Modular Container OS installer") {
		t.Errorf("narrow bar: %q", narrow)
	}
}
