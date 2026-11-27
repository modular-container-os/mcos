package config

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"mcos/tui/internal/system"
	"mcos/tui/internal/theme"
)

func init() { system.PingPause, system.PollPause = time.Millisecond, time.Millisecond }

func fakeHost() *system.Fake {
	return &system.Fake{
		Outputs: map[string]string{
			"localectl list-keymaps":                      "de\nde-nodeadkeys\nus\nfr\ndvorak\nmac-us\n",
			"localectl list-locales":                      "C.UTF-8\nde_DE.UTF-8\nen_US.UTF-8\nfi_FI.UTF-8\n",
			"timedatectl list-timezones":                  "Australia/Brisbane\nEurope/Berlin\nUTC\n",
			"hostnamectl hostname":                        "localhost\n",
			"nmcli -t -f DEVICE,TYPE,STATE device":        "eth0:ethernet:connected\n",
			"nmcli -t -f GENERAL.HWADDR device show eth0": `GENERAL.HWADDR:52\:54\:00\:12\:34\:56`,
			"nmcli -t -f UUID,TYPE,NAME connection show":  "11111111-0000-4000-8000-000000000001:802-3-ethernet:Wired connection 1\n",
			"nmcli -t device show eth0":                   "GENERAL.DEVICE:eth0\nGENERAL.STATE:100 (connected)\nIP4.ADDRESS[1]:10.0.2.15/24\nIP4.GATEWAY:10.0.2.2\n",
			"ip -4 -o addr show dev eth0 scope global":    "2: eth0    inet 10.0.2.15/24 brd 10.0.2.255 scope global dynamic noprefixroute eth0\n",
			"ip -4 route show default dev eth0":           "default via 10.0.2.2 proto dhcp src 10.0.2.15 metric 100\n",
			"ping -c 1 -W 2 -I eth0 10.0.2.2":             "ok\n",
		},
		Files: map[string]string{
			system.KeymapNamesFile: "de\tGerman\nde-nodeadkeys\tGerman (no dead keys)\ndvorak\tEnglish (Dvorak)\n",
			system.LocaleNamesFile: "de_DE.UTF-8\tDeutsch (Deutschland)\tGerman Germany\nfi_FI.UTF-8\tSuomi (Suomi)\tFinnish Finland\n",
			system.ISO3166Tab:      "AU\tAustralia\nDE\tGermany\n",
			system.ZoneTab:         "AU\t-2728+15302\tAustralia/Brisbane\tQueensland (most areas)\nDE\t+5230+01322\tEurope/Berlin\tmost of Germany\n",
		},
	}
}

var keyCodes = map[string]rune{
	"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "space": tea.KeySpace, "backspace": tea.KeyBackspace,
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
}

// press sends keys to the wizard and runs the commands they return (the
// apply commands and DoneMsg/BackMsg), like Bubble Tea would.
func press(t *testing.T, w *Wizard, keys ...string) {
	t.Helper()
	for _, k := range keys {
		var msg tea.KeyPressMsg
		if c, ok := keyCodes[k]; ok {
			msg = tea.KeyPressMsg{Code: c}
		} else {
			msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		}
		feed(w, msg)
	}
}

// typeText types s character by character.
func typeText(t *testing.T, w *Wizard, s string) {
	t.Helper()
	for _, r := range s {
		feed(w, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func feed(w *Wizard, msg tea.Msg) {
	queue := []tea.Msg{msg}
	for len(queue) > 0 {
		m := queue[0]
		queue = queue[1:]
		_, cmd := w.Update(m)
		if cmd == nil {
			continue
		}
		// The pages' commands return at once with a fake host; the text
		// inputs' cursor blinking (a timer) is dropped.
		res := make(chan tea.Msg, 1)
		go func() { res <- cmd() }()
		select {
		case out := <-res:
			switch out.(type) {
			case DoneMsg, BackMsg, appliedMsg, finishedMsg:
				queue = append(queue, out)
			}
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func newWizard(h system.Host) *Wizard {
	w := NewWizard(h, theme.Header{Title: "Modular Container OS setup", Version: "0.12.0"}, "Modular Container OS", FirstbootPages())
	w.Update(tea.WindowSizeMsg{Width: 80, Height: 25})
	return w
}

func view(w *Wizard) string { return w.View().Content }

// Pages of FirstbootPages
const (
	pKeyboard = iota
	pLanguage
	pTimezone
	pHostname
	pNetwork
	pNTP
	pUser
)

// show makes page i the current one, as the wizard does.
func show(w *Wizard, i int) {
	w.cur = i
	if cmd := w.enter(); cmd != nil {
		feed(w, cmd())
	}
}

func TestFirstbootHappyPath(t *testing.T) {
	ntpCheck = func(string) error { return nil }
	h := fakeHost()
	w := newWizard(h)

	press(t, w, "down", "down", "enter") // keyboard: us, gb, [de]
	if w.cur != pLanguage {
		t.Fatalf("after keyboard: page %d", w.cur)
	}
	typeText(t, w, "finnish") // the English name finds Suomi
	if !strings.Contains(view(w), "Suomi (Suomi)") {
		t.Fatalf("search by English name:\n%s", view(w))
	}
	press(t, w, "enter")
	typeText(t, w, "brisbane")
	if !strings.Contains(view(w), "Australia, Queensland (most areas)") {
		t.Fatalf("time zone description:\n%s", view(w))
	}
	press(t, w, "enter")
	if w.cur != pHostname {
		t.Fatalf("not on the host name page: %d", w.cur)
	}
	press(t, w, "enter", "enter") // to the button, apply
	if w.cur != pNetwork {
		t.Fatalf("not on the network page: %d\n%s", w.cur, view(w))
	}
	// The defaults (DHCP) are applied on entering, then shown with what the device got
	if v := view(w); !strings.Contains(v, "eth0 (connected)  dhcp 10.0.2.15/24 via 10.0.2.2 (ok)") {
		t.Fatalf("network overview:\n%s", v)
	}
	press(t, w, "down", "enter") // Continue
	press(t, w, "enter")         // NTP: default server
	if w.cur != pUser {
		t.Fatalf("not on the user page: %d\n%s", w.cur, view(w))
	}
	typeText(t, w, "admin")
	press(t, w, "enter")
	typeText(t, w, "pw1")
	press(t, w, "enter")
	typeText(t, w, "pw1")
	press(t, w, "enter") // to "Create and continue"
	if w.cur != pUser || !strings.Contains(view(w), "< Create and continue >") {
		t.Fatalf("user page:\n%s", view(w))
	}
	press(t, w, "enter")
	if w.cur != len(w.pages) {
		t.Fatalf("not on the summary: page %d\n%s", w.cur, view(w))
	}
	sum := view(w)
	for _, s := range []string{"Keyboard:", "de", "fi_FI.UTF-8", "Australia/Brisbane", "Host name:", "mcos", "eth0:", "dhcp 10.0.2.15/24 via 10.0.2.2 (ok)", "0.pool.ntp.org", "admin (use sudo"} {
		if !strings.Contains(sum, s) {
			t.Errorf("summary lacks %q:\n%s", s, sum)
		}
	}
	press(t, w, "enter")
	if !w.Finished() {
		t.Fatal("not finished")
	}

	log := strings.Join(h.Changes(), "\n")
	for _, s := range []string{
		"systemctl restart systemd-vconsole-setup.service",
		"systemctl set-environment LANG=fi_FI.UTF-8",
		"ln -sf ../usr/share/zoneinfo/Australia/Brisbane /etc/localtime",
		"hostnamectl hostname mcos",
		"nmcli connection delete 11111111-0000-4000-8000-000000000001",
		"nmcli connection add type ethernet con-name eth0 ifname eth0",
		"write /etc/systemd/timesyncd.conf.d/ntp.conf",
		"useradd --create-home --user-group --groups wheel --shell /bin/bash admin",
		"usermod --password '!*' root",
		"write /var/lib/mcos/firstboot.done",
	} {
		if !strings.Contains(log, s) {
			t.Errorf("changes lack %q:\n%s", s, log)
		}
	}
	if strings.Contains(log, "authorized_keys") {
		t.Error("SSH key written")
	}
	if h.Files[system.VConsoleConf] != "KEYMAP=de\n" {
		t.Errorf("keymap %q", h.Files[system.VConsoleConf])
	}
	if h.Stdin["chpasswd"] != "admin:pw1\n" {
		t.Errorf("chpasswd %q", h.Stdin["chpasswd"])
	}
	if c := h.Changes(); !strings.Contains(c[len(c)-1], system.FirstbootDone) {
		t.Errorf("last change %q, want the done marker", c[len(c)-1])
	}
}

func TestDescriptions(t *testing.T) {
	w := newWizard(fakeHost())
	typeText(t, w, "mac")
	if v := view(w); !strings.Contains(v, "mac-us") || !strings.Contains(v, "console keymap") {
		t.Errorf("keymap without XKB description:\n%s", v)
	}
	press(t, w, "esc")
	typeText(t, w, "dvorak")
	if v := view(w); !strings.Contains(v, "English (Dvorak)") {
		t.Errorf("keymap description:\n%s", v)
	}
}

func TestUserPageValidation(t *testing.T) {
	h := fakeHost()
	w := newWizard(h)
	show(w, pUser)
	typeText(t, w, "root")
	press(t, w, "enter", "enter", "enter", "enter")
	if !strings.Contains(view(w), "other than root") || w.cur != pUser {
		t.Fatalf("root accepted:\n%s", view(w))
	}
	// The error put the focus on the name
	for range 4 {
		press(t, w, "backspace")
	}
	typeText(t, w, "ops")
	press(t, w, "tab")
	typeText(t, w, "a")
	press(t, w, "tab")
	typeText(t, w, "b")
	press(t, w, "tab", "enter")
	if !strings.Contains(view(w), "do not match") || w.cur != pUser {
		t.Fatalf("mismatch accepted:\n%s", view(w))
	}
	if got := w.pages[pUser].(*userPage).inputs[fUser].Value(); got != "ops" {
		t.Errorf("user name %q, want ops", got)
	}
	if strings.Contains(strings.Join(h.Changes(), "\n"), "useradd") {
		t.Error("user created despite errors")
	}
}

func TestHostnameValidation(t *testing.T) {
	h := fakeHost()
	w := newWizard(h)
	show(w, pHostname)
	for range 4 {
		press(t, w, "backspace")
	}
	typeText(t, w, "bad_name")
	press(t, w, "enter", "enter")
	if w.cur != pHostname || !strings.Contains(view(w), "host name:") {
		t.Fatalf("invalid host name accepted:\n%s", view(w))
	}
}

func TestApplyErrorStaysOnPage(t *testing.T) {
	h := fakeHost()
	h.Fail = map[string]error{"systemctl restart systemd-vconsole-setup.service": errors.New("vconsole failed")}
	w := newWizard(h)
	press(t, w, "enter")
	if w.cur != 0 || !strings.Contains(view(w), "vconsole failed") {
		t.Fatalf("apply error not shown:\n%s", view(w))
	}
}

func TestBackAndSearch(t *testing.T) {
	w := newWizard(fakeHost())
	press(t, w, "enter")
	if w.cur != 1 {
		t.Fatal("keyboard not applied")
	}
	typeText(t, w, "xyz")
	if !strings.Contains(view(w), "no match") {
		t.Errorf("search:\n%s", view(w))
	}
	press(t, w, "esc") // clears the search
	if w.cur != 1 || strings.Contains(view(w), "no match") {
		t.Fatalf("Esc with a search must clear it:\n%s", view(w))
	}
	press(t, w, "esc") // back
	if w.cur != 0 {
		t.Fatalf("Esc must go back, page %d", w.cur)
	}
	press(t, w, "esc") // first page: stays
	if w.cur != 0 {
		t.Fatal("went before the first page")
	}
	typeText(t, w, "dvorak")
	press(t, w, "enter")
	if p := w.pages[0].(*listPage); p.applied != "dvorak" {
		t.Errorf("applied %q, want dvorak", p.applied)
	}
}

func TestNetworkStaticForm(t *testing.T) {
	h := fakeHost()
	delete(h.Outputs, "ping -c 1 -W 2 -I eth0 10.0.2.2")
	w := newWizard(h)
	show(w, pNetwork)
	if v := view(w); !strings.Contains(v, "(no answer)") {
		t.Fatalf("gateway without an answer:\n%s", v)
	}
	press(t, w, "enter")         // edit eth0
	press(t, w, "down", "right") // IPv4: static
	press(t, w, "down")
	typeText(t, w, "10.0.2.99")
	press(t, w, "down", "down", "down", "down", "enter") // gateway, DNS, speed, Apply
	if !strings.Contains(view(w), "address/prefix") {
		t.Fatalf("address without prefix accepted:\n%s", view(w))
	}
	press(t, w, "up", "up", "up", "up")
	typeText(t, w, "/24")
	press(t, w, "down")
	typeText(t, w, "10.0.2.2")
	press(t, w, "down", "down", "right", "down", "enter") // DNS, speed 100, Apply
	v := view(w)
	if w.pages[pNetwork].(*networkPage).mode != netOverview || !strings.Contains(v, "static 10.0.2.99/24 via 10.0.2.2") || !strings.Contains(v, "(no answer)") {
		t.Fatalf("overview after Apply:\n%s", v)
	}
	log := strings.Join(h.Changes(), "\n")
	if !strings.Contains(log, "ipv4.method manual ipv4.addresses 10.0.2.99/24 ipv4.gateway 10.0.2.2 802-3-ethernet.auto-negotiate no 802-3-ethernet.speed 100") {
		t.Errorf("changes: %v", h.Changes())
	}
	if w.cur != pNetwork {
		t.Error("Apply of a device must stay on the network page")
	}
}

func TestNTPFailure(t *testing.T) {
	ntpCheck = func(string) error { return errors.New("timeout") }
	defer func() { ntpCheck = func(string) error { return nil } }()
	w := newWizard(fakeHost())
	show(w, pNTP)
	press(t, w, "enter")
	if !strings.Contains(view(w), "could not be validated") {
		t.Fatalf("view:\n%s", view(w))
	}
	press(t, w, "right", "enter") // continue without a check
	if w.cur != pUser {
		t.Fatalf("not on the user page: %d", w.cur)
	}
	show(w, len(w.pages))
	if !strings.Contains(view(w), "(not validated)") {
		t.Fatalf("summary:\n%s", view(w))
	}
}

func TestViewsFit(t *testing.T) {
	w := newWizard(fakeHost())
	for i := 0; i <= len(w.pages); i++ {
		show(w, i)
		v := view(w)
		ls := strings.Split(v, "\n")
		if len(ls) > 25 {
			t.Errorf("page %d: %d lines", i, len(ls))
		}
		for _, l := range ls {
			if lipgloss.Width(l) > 80 {
				t.Errorf("page %d: line of %d cells: %q", i, lipgloss.Width(l), l)
			}
		}
		if !strings.Contains(ls[0], "Version 0.12.0") {
			t.Errorf("page %d: header %q", i, ls[0])
		}
	}
}

func TestListPagesSameSize(t *testing.T) {
	w := newWizard(fakeHost())
	lines := func() int { return strings.Count(view(w), "\n") + 1 }
	boxTop := func() int { return strings.Index(view(w), "┌") }
	show(w, pKeyboard)
	n, top := lines(), boxTop()
	for _, page := range []int{pKeyboard, pLanguage, pTimezone} {
		show(w, page)
		for _, search := range []string{"", "e", "xyz-no-match"} {
			press(t, w, "esc") // clear the search (on the first page Esc stays)
			show(w, page)
			typeText(t, w, search)
			v := view(w)
			if lines() != n || boxTop() != top {
				t.Errorf("page %d, search %q: %d lines, box at %d; want %d, %d:\n%s", page, search, lines(), boxTop(), n, top, v)
			}
			// The count line is always there
			if !strings.Contains(v, " of ") && !strings.Contains(v, "no match") {
				t.Errorf("page %d, search %q: no count line:\n%s", page, search, v)
			}
		}
	}
}
