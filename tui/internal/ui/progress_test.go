package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"mcos/tui/internal/theme"
)

// fakeInstall is the log and status file of an install, and a clock.
type fakeInstall struct {
	t      *testing.T
	log    string
	status string
	clock  time.Time
}

func newFakeInstall(t *testing.T) (*fakeInstall, *Progress) {
	dir := t.TempDir()
	f := &fakeInstall{t: t, log: filepath.Join(dir, "log"), status: filepath.Join(dir, "rc"), clock: time.Unix(1000, 0)}
	m := NewProgress(theme.Header{Title: "Modular Container OS installer", Version: "0.12.7"}, "Modular Container OS", "/dev/sda", f.log, f.status)
	m.now = func() time.Time { return f.clock }
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 25})
	m.Init()
	return f, m
}

func (f *fakeInstall) write(s string) {
	f.t.Helper()
	fh, err := os.OpenFile(f.log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		f.t.Fatal(err)
	}
	defer fh.Close()
	if _, err := fh.WriteString(s); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeInstall) finish(rc string) {
	f.t.Helper()
	if err := os.WriteFile(f.status, []byte(rc), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// tickAfter moves the clock on by d and sends a tick; returns its command.
func (f *fakeInstall) tickAfter(m *Progress, d time.Duration) tea.Cmd {
	f.clock = f.clock.Add(d)
	_, cmd := m.Update(progressTick(f.clock))
	return cmd
}

func pressP(m *Progress, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		var msg tea.KeyPressMsg
		if c, ok := keyCodes[k]; ok {
			msg = tea.KeyPressMsg{Code: c}
		} else {
			msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		}
		_, cmd = m.Update(msg)
	}
	return cmd
}

func screen(m *Progress) string { return m.View().Content }

func TestProgressFollowsSteps(t *testing.T) {
	f, m := newFakeInstall(t)
	if !strings.Contains(screen(m), "Starting") {
		t.Fatalf("no start step before the log exists:\n%s", screen(m))
	}

	f.write("@step Erasing /dev/sda\nsome output\n@step Install")
	f.tickAfter(m, time.Second)
	if m.step != "Erasing /dev/sda" {
		t.Fatalf("step %q, want the last complete one", m.step)
	}
	f.write("ing (attempt 1 of 2)\n")
	if cmd := f.tickAfter(m, 65*time.Second); isQuit(cmd) {
		t.Fatal("quit while the install runs")
	}
	s := screen(m)
	for _, want := range []string{"Installing Modular Container OS on /dev/sda", "Installing (attempt 1 of 2)", "Elapsed time 1:06"} {
		if !strings.Contains(s, want) {
			t.Errorf("screen lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "@step") || strings.Contains(s, "some output") {
		t.Errorf("running screen shows log lines:\n%s", s)
	}
	if cmd := pressP(m, "enter"); cmd != nil || m.action != ProgressNone {
		t.Fatal("a key while the install runs must do nothing")
	}
}

func TestProgressSuccessCountsDown(t *testing.T) {
	f, m := newFakeInstall(t)
	f.write("@step Installing\n")
	f.finish("0\n")
	f.tickAfter(m, time.Second)
	if !m.done || m.rc != 0 {
		t.Fatalf("done %v rc %d, want finished with 0", m.done, m.rc)
	}
	if s := screen(m); !strings.Contains(s, "Installation complete") || !strings.Contains(s, "Rebooting in 10 s") {
		t.Fatalf("success screen:\n%s", s)
	}
	if cmd := f.tickAfter(m, 9500*time.Millisecond); isQuit(cmd) {
		t.Fatal("rebooted before 10 s")
	}
	if s := screen(m); !strings.Contains(s, "Rebooting in 1 s") {
		t.Fatalf("countdown:\n%s", s)
	}
	if cmd := f.tickAfter(m, 500*time.Millisecond); !isQuit(cmd) {
		t.Fatal("no reboot after 10 s")
	}
	if a, rc := m.Result(); a != RebootDone || rc != 0 {
		t.Fatalf("result %v %d", a, rc)
	}
}

func TestProgressSuccessEnterReboots(t *testing.T) {
	f, m := newFakeInstall(t)
	f.finish("0")
	f.tickAfter(m, time.Second)
	if cmd := pressP(m, "enter"); !isQuit(cmd) || m.action != RebootDone {
		t.Fatalf("Enter on success: action %v", m.action)
	}
}

func TestProgressStatusNotComplete(t *testing.T) {
	f, m := newFakeInstall(t)
	f.finish("")
	f.tickAfter(m, time.Second)
	if m.done {
		t.Fatal("an empty status file counts as finished")
	}
}

func TestProgressFailure(t *testing.T) {
	for _, tc := range []struct {
		keys []string
		want ProgressAction
	}{
		{[]string{"enter"}, RetryChosen},
		{[]string{"right", "enter"}, RebootChosen},
		{[]string{"tab", "tab", "enter"}, ShellChosen},
		{[]string{"left", "enter"}, ShellChosen},
	} {
		f, m := newFakeInstall(t)
		f.write("@step Installing\n")
		for i := range 20 {
			f.write("line " + string(rune('a'+i)) + "\n")
		}
		f.write("Failed to create new partition\r") // last line without newline
		f.finish("1")
		f.tickAfter(m, time.Second)
		s := screen(m)
		for _, want := range []string{"Installation on /dev/sda failed (exit code 1).", "Failed to create new partition", "Try again", "Reboot", "Shell"} {
			if !strings.Contains(s, want) {
				t.Errorf("failure screen lacks %q:\n%s", want, s)
			}
		}
		if strings.Contains(s, "line a") {
			t.Errorf("failure screen shows more than the end of the log:\n%s", s)
		}
		if cmd := f.tickAfter(m, time.Minute); isQuit(cmd) {
			t.Fatal("quit by itself after a failure")
		}
		if cmd := pressP(m, tc.keys...); !isQuit(cmd) {
			t.Fatalf("%v: no quit", tc.keys)
		}
		if a, rc := m.Result(); a != tc.want || rc != 1 {
			t.Errorf("%v: result %v %d, want %v 1", tc.keys, a, rc, tc.want)
		}
	}
}

func TestCleanLine(t *testing.T) {
	for in, want := range map[string]string{
		"plain":            "plain",
		"10%\r20%\r30%":    "30%",
		"done\r":           "done",
		"a\tb\x1b[1mc\x07": "a b[1mc",
	} {
		if got := cleanLine(in); got != want {
			t.Errorf("cleanLine(%q) = %q, want %q", in, got, want)
		}
	}
}

// hasClearScreen tells whether cmd (a batch) clears the screen.
func hasClearScreen(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		return false
	}
	want := fmt.Sprintf("%T", tea.ClearScreen())
	for _, c := range batch {
		if c != nil && fmt.Sprintf("%T", c()) == want {
			return true
		}
	}
	return false
}

func TestProgressRepaintsOnChange(t *testing.T) {
	f, m := newFakeInstall(t)
	f.write("@step Erasing /dev/sda\n")
	if !hasClearScreen(f.tickAfter(m, time.Second)) {
		t.Error("no full repaint after a new step")
	}
	f.write("output\n")
	if hasClearScreen(f.tickAfter(m, time.Second)) {
		t.Error("full repaint without a new step")
	}
	f.finish("0")
	if !hasClearScreen(f.tickAfter(m, time.Second)) {
		t.Error("no full repaint when the install ended")
	}
}
