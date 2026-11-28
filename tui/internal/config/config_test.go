package config

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"mcos/tui/internal/system"
	"mcos/tui/internal/theme"
)

func init() {
	system.PingPause, system.PollPause, system.CarrierWait = time.Millisecond, time.Millisecond, 20*time.Millisecond
}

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
			"ip -6 -o addr show dev eth0":                 "2: eth0    inet6 fec0::5054:ff:fe12:3456/64 scope site dynamic mngtmpaddr \\       valid_lft 86393sec preferred_lft 14393sec\n2: eth0    inet6 fe80::5054:ff:fe12:3456/64 scope link \\       valid_lft forever preferred_lft forever\n",
			"ip -6 route show default dev eth0":           "default via fe80::2 proto ra metric 100 expires 1798sec pref medium\n",
			"ping -c 1 -W 2 -I eth0 fe80::2":              "ok\n",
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
	"home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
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
		queue = append(queue, run(cmd)...)
	}
}

// run runs cmd (and the commands of a batch) and returns the messages the
// pages act on. A command that doesn't return within 100 ms (the inputs'
// cursor blinking, the network poll timer) is dropped.
func run(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	res := make(chan tea.Msg, 1)
	go func() { res <- cmd() }()
	select {
	case out := <-res:
		switch out := out.(type) {
		case tea.BatchMsg:
			var msgs []tea.Msg
			for _, c := range out {
				msgs = append(msgs, run(c)...)
			}
			return msgs
		case DoneMsg, BackMsg, appliedMsg, finishedMsg, netPolled:
			return []tea.Msg{out}
		}
	case <-time.After(100 * time.Millisecond):
	}
	return nil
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
	for _, m := range run(w.enter()) {
		feed(w, m)
	}
}

func TestFirstbootHappyPath(t *testing.T) {
	ntpCheck = func(string) error { return nil }
	h := fakeHost()
	w := newWizard(h)

	press(t, w, "down", "down", "enter") // keyboard: us, gb, [de] chosen
	if v := plain(w); w.cur != pKeyboard || !strings.Contains(v, "Enter apply and continue") {
		t.Fatalf("Enter in the list must only choose (focus on the button):\n%s", v)
	}
	press(t, w, "enter") // Apply and continue
	if w.cur != pLanguage {
		t.Fatalf("after keyboard: page %d", w.cur)
	}
	typeText(t, w, "finnish") // the English name finds Suomi
	if !strings.Contains(view(w), "Suomi (Suomi)") {
		t.Fatalf("search by English name:\n%s", view(w))
	}
	press(t, w, "tab", "enter") // Tab chooses as well
	typeText(t, w, "brisbane")
	if !strings.Contains(view(w), "Australia, Queensland (most areas)") {
		t.Fatalf("time zone description:\n%s", view(w))
	}
	press(t, w, "enter", "enter")
	if w.cur != pHostname {
		t.Fatalf("not on the host name page: %d", w.cur)
	}
	press(t, w, "enter", "enter") // to the button, apply
	if w.cur != pNetwork {
		t.Fatalf("not on the network page: %d\n%s", w.cur, view(w))
	}
	// The defaults (DHCP) are applied on entering, then shown with what the device got
	// Two rows per device: IPv4 and IPv6 (off by default); no hint line
	if v := plain(w); !strings.Contains(v, "eth0 (connected)  IPv4 dhcp 10.0.2.15/24 via 10.0.2.2 (ok)") ||
		!regexp.MustCompile(`\n *│ *  {16}  IPv6 off`).MatchString(v) || strings.Contains(v, "Enter on a device") {
		t.Fatalf("network overview:\n%s", v)
	}
	press(t, w, "down", "enter")  // Continue
	press(t, w, "enter", "enter") // NTP: default server; to the button, apply
	if w.cur != pUser {
		t.Fatalf("not on the user page: %d\n%s", w.cur, view(w))
	}
	typeText(t, w, "admin")
	press(t, w, "enter")
	typeText(t, w, "pw1")
	press(t, w, "enter")
	typeText(t, w, "pw1")
	press(t, w, "enter") // to "Apply and continue"
	if w.cur != pUser || !strings.Contains(view(w), "< Apply and continue >") {
		t.Fatalf("user page:\n%s", view(w))
	}
	press(t, w, "enter")
	if w.cur != len(w.pages) {
		t.Fatalf("not on the summary: page %d\n%s", w.cur, view(w))
	}
	sum := view(w)
	for _, s := range []string{"Keyboard:", "de", "fi_FI.UTF-8", "Australia/Brisbane", "Hostname:", "mcos", "eth0:", "IPv4 dhcp 10.0.2.15/24 via 10.0.2.2 (ok)", "IPv6 off", "0.pool.ntp.org", "admin (use sudo"} {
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
	if w.cur != pHostname || !strings.Contains(view(w), "hostname:") {
		t.Fatalf("invalid host name accepted:\n%s", view(w))
	}
}

func TestApplyErrorStaysOnPage(t *testing.T) {
	h := fakeHost()
	h.Fail = map[string]error{"systemctl restart systemd-vconsole-setup.service": errors.New("vconsole failed")}
	w := newWizard(h)
	press(t, w, "enter", "enter")
	if w.cur != 0 || !strings.Contains(view(w), "vconsole failed") {
		t.Fatalf("apply error not shown:\n%s", view(w))
	}
}

func TestBackAndSearch(t *testing.T) {
	w := newWizard(fakeHost())
	press(t, w, "enter", "enter")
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
	press(t, w, "enter", "up") // chosen, back to the list: nothing applied
	if p := w.pages[0].(*listPage); p.applied != "us" || p.onApply {
		t.Fatalf("applied %q, on the button %v", p.applied, p.onApply)
	}
	press(t, w, "enter", "enter")
	if p := w.pages[0].(*listPage); p.applied != "dvorak" {
		t.Errorf("applied %q, want dvorak", p.applied)
	}
}

// netPage is the network page of a wizard.
func netPage(w *Wizard) *networkPage { return w.pages[pNetwork].(*networkPage) }

func TestNetworkStaticForm(t *testing.T) {
	h := fakeHost()
	delete(h.Outputs, "ping -c 1 -W 2 -I eth0 10.0.2.2")
	w := newWizard(h)
	show(w, pNetwork)
	if v := view(w); !strings.Contains(v, "(no answer)") {
		t.Fatalf("gateway without an answer:\n%s", v)
	}
	p := netPage(w)
	press(t, w, "enter")         // edit eth0
	press(t, w, "down", "right") // IPv4: static
	press(t, w, "down")
	typeText(t, w, "10.0.2.99")
	press(t, w, "down") // Mask: /24 by default
	if v := plain(w); !strings.Contains(v, "> Mask         [/24  255.255.255.0 ▼]") || !strings.Contains(v, "Enter list") {
		t.Fatalf("mask field:\n%s", v)
	}
	// Enter opens the list over the form, the current mask selected
	press(t, w, "enter")
	v := plain(w)
	if p.sel == nil || !strings.Contains(v, "> /24  255.255.255.0") || !strings.Contains(v, "/23  255.255.254.0") || !strings.Contains(v, "Esc close") {
		t.Fatalf("mask list:\n%s", v)
	}
	press(t, w, "up", "up", "enter")
	if v := plain(w); p.sel != nil || !strings.Contains(v, "[/22  255.255.252.0 ▼]") {
		t.Fatalf("after choosing /22:\n%s", v)
	}
	// Esc closes the list without a change, and stays in the form
	press(t, w, "enter", "down", "esc")
	if v := plain(w); p.sel != nil || p.mode != netForm || !strings.Contains(v, "[/22  255.255.252.0 ▼]") {
		t.Fatalf("after Esc in the list (mode %d):\n%s", p.mode, v)
	}
	// ←/→ step through the masks without the list
	press(t, w, "right", "right", "left")
	if p.mask4 != 23 {
		t.Fatalf("mask /%d after ←/→, want /23", p.mask4)
	}
	// A prefix typed into the address goes to the mask, if the list has it
	press(t, w, "up")
	typeText(t, w, "/4")
	press(t, w, "down")
	if v := plain(w); !strings.Contains(v, "prefix /4: choose one under Mask") {
		t.Fatalf("prefix not offered:\n%s", v)
	}
	press(t, w, "up", "backspace", "backspace")
	typeText(t, w, "/25")
	press(t, w, "down")
	if v := plain(w); p.mask4 != 25 || p.fInputs[nfAddress].Value() != "10.0.2.99" || !strings.Contains(v, "[/25  255.255.255.128 ▼]") {
		t.Fatalf("pasted prefix (mask /%d, address %q):\n%s", p.mask4, p.fInputs[nfAddress].Value(), v)
	}
	press(t, w, "down")
	typeText(t, w, "10.0.2.2")
	press(t, w, "down", "down", "down", "right", "down", "enter") // DNS, IPv6, speed 100, Apply
	// On 80 columns the gateway gives way to the speed; the summary has all
	v = plain(w)
	if p.mode != netOverview || !strings.Contains(v, "IPv4 static 10.0.2.99/25, 100 Mbit") || !strings.Contains(v, "(no answer)") {
		t.Fatalf("overview after Apply:\n%s", v)
	}
	if sum := p.Summary(); sum[0].Value != "IPv4 static 10.0.2.99/25 via 10.0.2.2, 100 Mbit full duplex (no answer)" || sum[1] != (Line{"", "IPv6 off"}) {
		t.Errorf("summary %q", sum)
	}
	log := strings.Join(h.Changes(), "\n")
	if !strings.Contains(log, "ipv4.method manual ipv4.addresses 10.0.2.99/25 ipv4.gateway 10.0.2.2 ipv6.method disabled 802-3-ethernet.auto-negotiate no 802-3-ethernet.speed 100") {
		t.Errorf("changes: %v", h.Changes())
	}
	if w.cur != pNetwork {
		t.Error("Apply of a device must stay on the network page")
	}
	// The form opens again with the address and mask split
	press(t, w, "enter")
	if p.fInputs[nfAddress].Value() != "10.0.2.99" || p.mask4 != 25 {
		t.Errorf("form again: address %q, mask /%d", p.fInputs[nfAddress].Value(), p.mask4)
	}
}

func TestNetworkIPv6Manual(t *testing.T) {
	h := fakeHost()
	w := newWizard(h)
	show(w, pNetwork)
	p := netPage(w)
	press(t, w, "enter")                        // edit eth0
	press(t, w, "down", "down", "down", "left") // IPv6: off, back round to manual
	v := plain(w)
	for _, s := range []string{"> IPv6         < manual >", "IPv6 address", "IPv6 prefix  [/64  subnet (SLAAC) ▼]", "IPv6 gateway", "IPv6 DNS"} {
		if !strings.Contains(v, s) {
			t.Fatalf("manual IPv6 lacks %q:\n%s", s, v)
		}
	}
	press(t, w, "down")
	typeText(t, w, "2001:db8::10")
	press(t, w, "down", "enter") // the prefix list
	if v := plain(w); p.sel == nil || !strings.Contains(v, "> /64   subnet (SLAAC)") {
		t.Fatalf("prefix list:\n%s", v)
	}
	press(t, w, "up", "up", "enter")
	if v := plain(w); !strings.Contains(v, "[/56  site ▼]") {
		t.Fatalf("after choosing /56:\n%s", v)
	}
	press(t, w, "right", "right") // back to /64
	press(t, w, "down")
	typeText(t, w, "2001:db8:1::1") // not in the prefix
	press(t, w, "down")
	typeText(t, w, "2001:db8::53")
	press(t, w, "down", "down", "enter") // Speed, Apply
	if v := plain(w); p.mode != netForm || !strings.Contains(v, "IPv6 gateway 2001:db8:1::1 is not in 2001:db8::/64") {
		t.Fatalf("gateway outside the prefix (mode %d):\n%s", p.mode, v)
	}
	press(t, w, "up", "up", "up")
	for range "2001:db8:1::1" {
		press(t, w, "backspace")
	}
	typeText(t, w, "fe80::1")
	press(t, w, "down", "down", "down", "enter")
	v = plain(w)
	if p.mode != netOverview || !strings.Contains(v, "IPv6 static 2001:db8::10/64 via fe80::1") {
		t.Fatalf("overview after Apply (mode %d):\n%s", p.mode, v)
	}
	if log := strings.Join(h.Changes(), "\n"); !strings.Contains(log, "ipv4.method auto ipv6.method manual ipv6.addresses 2001:db8::10/64 ipv6.gateway fe80::1 ipv6.dns 2001:db8::53 802-3-ethernet") {
		t.Errorf("changes: %v", h.Changes())
	}
	press(t, w, "enter") // the form again: address and prefix split
	if p.fInputs[nfAddress6].Value() != "2001:db8::10" || p.prefix6 != 64 {
		t.Errorf("form again: address %q, prefix /%d", p.fInputs[nfAddress6].Value(), p.prefix6)
	}
}

func TestNetworkIPv6Auto(t *testing.T) {
	h := fakeHost()
	w := newWizard(h)
	show(w, pNetwork)
	press(t, w, "enter")                         // edit eth0
	press(t, w, "down", "down", "down", "right") // IPv6: auto
	v := plain(w)
	if !strings.Contains(v, "< auto (SLAAC) >") || !strings.Contains(v, "IPv6 DNS") || strings.Contains(v, "IPv6 address") {
		t.Fatalf("auto IPv6 form:\n%s", v)
	}
	press(t, w, "down", "down", "down", "enter") // IPv6 DNS, Speed, Apply
	v = plain(w)
	// Too long for 80 columns: the gateway goes, its check stays
	if !strings.Contains(v, "IPv6 auto fec0::5054:ff:fe12:3456/64 (ok)") {
		t.Fatalf("overview:\n%s", v)
	}
	if log := strings.Join(h.Changes(), "\n"); !strings.Contains(log, "ipv4.method auto ipv6.method auto 802-3-ethernet") {
		t.Errorf("changes: %v", h.Changes())
	}
	// DHCPv6 without an answer: "(no address)"
	h.Outputs["ip -6 -o addr show dev eth0"] = ""
	h.Outputs["ip -6 route show default dev eth0"] = ""
	press(t, w, "enter", "down", "down", "down", "right", "down", "down", "down", "enter")
	if v := plain(w); !strings.Contains(v, "IPv6 dhcp (no address)") {
		t.Fatalf("DHCPv6 overview:\n%s", v)
	}
	if log := strings.Join(h.Changes(), "\n"); !strings.Contains(log, "ipv6.method dhcp") {
		t.Errorf("changes: %v", h.Changes())
	}
}

func TestSelectList(t *testing.T) {
	s := newSelectList(masks4, "/32")
	v := plainText(s.view(8))
	if !strings.Contains(v, "> /32  255.255.255.255") || !strings.Contains(v, "▲") || strings.Contains(v, "▼") || strings.Count(v, "\n") != 9 {
		t.Fatalf("at the end:\n%s", v)
	}
	key := func(k string) (*Item, bool) { return s.update(tea.KeyPressMsg{Code: keyCodes[k]}) }
	for k, want := range map[string]int{"home": 0, "end": 24, "pgup": 16, "pgdown": 24} {
		key(k)
		if s.cursor != want {
			t.Errorf("%s: cursor %d, want %d", k, s.cursor, want)
		}
	}
	key("home")
	if v := plainText(s.view(8)); !strings.Contains(v, "> /8 ") || strings.Contains(v, "▲") || !strings.Contains(v, "▼") {
		t.Fatalf("at the start:\n%s", v)
	}
	if it, closed := key("down"); it != nil || closed {
		t.Error("down closed the list")
	}
	if it, closed := key("enter"); !closed || it == nil || it.Value != "/9" {
		t.Errorf("enter: %v %v", it, closed)
	}
	if it, closed := key("esc"); !closed || it != nil {
		t.Errorf("esc: %v %v", it, closed)
	}
	// A short list shows all of it
	if n := strings.Count(plainText(newSelectList(masks4[:3], "/9").view(8)), "\n"); n != 4 {
		t.Errorf("short list: %d lines", n+1)
	}
	// overlay keeps the base around the box, and its size
	if got := overlay("aaaa\nbbbb\ncccc", 1, 1, "XY"); got != "aaaa\nbXYb\ncccc" {
		t.Errorf("overlay %q", got)
	}
	if got := overlay("aaaa\nbbbb\ncccc", 3, 5, "XY"); got != "aaaa\nbbbb\nccXY" {
		t.Errorf("overlay moved in: %q", got)
	}
	if got := overlay("aaaa\nbbbb\ncccc", 1, 0, "   ", "X"); got != "aX\nbbbb\ncccc" {
		t.Errorf("layers: %q", got)
	}
}

// TestNetworkFormFits: the longest form (static IPv4, manual IPv6, an error)
// fits an 80x25 console, and the open list doesn't change the box.
func TestNetworkFormFits(t *testing.T) {
	w := newWizard(fakeHost())
	show(w, pNetwork)
	p := netPage(w)
	press(t, w, "enter", "down", "right")                                // IPv4 static
	press(t, w, "down", "down", "down", "down", "down", "left")          // IPv6 manual
	press(t, w, "down", "down", "down", "down", "down", "down", "enter") // Apply without addresses
	v := plain(w)
	if p.err == nil {
		t.Fatalf("no error:\n%s", v)
	}
	for _, s := range []string{"Enabled", "Speed", "address: IPv4 address", "│ < Apply >", "< Cancel >"} {
		if !strings.Contains(v, s) {
			t.Errorf("form lacks %q:\n%s", s, v)
		}
	}
	check := func(v string) []string {
		t.Helper()
		// The outer box: from the first ┌ to the last └ (the list has its own)
		all := strings.Split(v, "\n")
		first, last := -1, -1
		for i, l := range all {
			if strings.Contains(l, "┌") && first < 0 {
				first = i
			}
			if strings.Contains(l, "└") {
				last = i
			}
		}
		box := all[first : last+1]
		for _, l := range strings.Split(v, "\n") {
			if lipgloss.Width(l) > 80 {
				t.Errorf("line of %d cells: %q", lipgloss.Width(l), l)
			}
		}
		for _, l := range box {
			l = strings.TrimSpace(l)
			if !strings.ContainsAny(l[:3], "│┌└") || !strings.ContainsAny(l[len(l)-3:], "│┐┘") || lipgloss.Width(l) != lipgloss.Width(strings.TrimSpace(box[0])) {
				t.Errorf("box line %q", l)
			}
		}
		return box
	}
	check(v)
	// The list of the mask over the form: the box stays as it is (opening
	// the list clears the error)
	for range 9 {
		press(t, w, "up")
	}
	if p.fFocus != nfMask {
		t.Fatalf("focus %d, want the mask", p.fFocus)
	}
	press(t, w, "enter")
	v = plain(w)
	withList := check(v)
	// The current entry on the mask's line
	if !regexp.MustCompile(`> Mask        │> /24  255.255.255.0`).MatchString(v) {
		t.Errorf("list not at the field:\n%s", v)
	}
	press(t, w, "esc")
	if without := check(plain(w)); len(withList) != len(without) {
		t.Errorf("box with the list: %d lines, without %d:\n%s", len(withList), len(without), v)
	}
	// The list sits right of the labels, the mask's label stays readable
	if !regexp.MustCompile(`> Mask        [│┌└]`).MatchString(v) {
		t.Errorf("mask label covered:\n%s", v)
	}
}

func TestNTPFailure(t *testing.T) {
	ntpCheck = func(string) error { return errors.New("timeout") }
	defer func() { ntpCheck = func(string) error { return nil } }()
	w := newWizard(fakeHost())
	show(w, pNTP)
	press(t, w, "enter", "enter")
	if v := plain(w); !strings.Contains(v, "could not be validated") || !strings.Contains(v, "│ < Try again >   < Continue without a check >") {
		t.Fatalf("view:\n%s", v)
	}
	// Try again: back to the field, the button is Apply and continue again
	press(t, w, "enter")
	if v := plain(w); w.cur != pNTP || !strings.Contains(v, "│ < "+applyLabel+" >") || strings.Contains(v, "Try again") {
		t.Fatalf("after Try again:\n%s", v)
	}
	press(t, w, "enter", "enter")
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

// plain is the view without colours.
func plain(w *Wizard) string { return plainText(view(w)) }

// plainText is s without colours.
func plainText(s string) string {
	return regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(s, "")
}

func TestStepNames(t *testing.T) {
	w := newWizard(fakeHost())
	names := []string{"Keyboard layout", "Language", "Timezone", "Hostname", "Network", "NTP server", "Administrator"}
	for i, name := range names {
		show(w, i)
		want := fmt.Sprintf("Step %d of %d: %s", i+1, len(names), name)
		v := plain(w)
		if !strings.Contains(v, want) {
			t.Errorf("page %d: no %q:\n%s", i, want, v)
		}
		// The page does not repeat the name below the step line (except
		// the field label of the hostname page)
		if strings.Count(v, name) > 1 && i != pHostname {
			t.Errorf("page %d: %q shown twice:\n%s", i, name, v)
		}
	}
}

func TestNetworkFormCancel(t *testing.T) {
	h := fakeHost()
	w := newWizard(h)
	show(w, pNetwork)
	press(t, w, "enter") // edit eth0
	v := plain(w)
	if !strings.Contains(v, "Step 5 of 7: Configure network device") {
		t.Fatalf("form title:\n%s", v)
	}
	// Apply at the left end, Cancel at the right end of one row
	var row string
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "< Apply >") {
			row = l
		}
	}
	if !strings.Contains(row, "< Cancel >") || strings.Index(row, "< Cancel >")-strings.Index(row, "< Apply >") < 40 {
		t.Fatalf("button row %q", row)
	}
	before := len(h.Changes())
	press(t, w, "down", "right") // IPv4: static (not applied)
	press(t, w, "up", "up")      // Enabled, then round to Cancel
	p := w.pages[pNetwork].(*networkPage)
	if p.fFocus != nfCancel {
		t.Fatalf("focus %d, want Cancel", p.fFocus)
	}
	press(t, w, "left", "right", "enter") // ←/→ between Apply and Cancel
	if p.mode != netOverview || !p.ifaces[0].DHCP || len(h.Changes()) != before {
		t.Fatalf("Cancel applied something or stayed in the form: mode %d, changes %v", p.mode, h.Changes()[before:])
	}
	if w.cur != pNetwork || !strings.Contains(plain(w), "Step 5 of 7: Network") {
		t.Fatalf("not back on the overview:\n%s", view(w))
	}
}

func TestNetworkPolls(t *testing.T) {
	h := fakeHost()
	w := newWizard(h)
	show(w, pNetwork)
	p := w.pages[pNetwork].(*networkPage)
	// The lease changes behind the page's back
	h.Outputs["ip -4 -o addr show dev eth0 scope global"] = "2: eth0    inet 10.0.2.77/24 scope global dynamic eth0\n"
	feed(w, netTick{p.gen - 1}) // a tick of an earlier visit: ignored
	if strings.Contains(view(w), "10.0.2.77") {
		t.Fatalf("stale tick polled:\n%s", view(w))
	}
	feed(w, netTick{p.gen})
	if v := plain(w); !strings.Contains(v, "dhcp 10.0.2.77/24 via 10.0.2.2 (ok)") {
		t.Fatalf("poll not shown:\n%s", v)
	}
	// A poll that started before an apply doesn't overwrite its status
	stale := p.poll()().(netPolled)
	h.Outputs["ip -4 -o addr show dev eth0 scope global"] = "2: eth0    inet 10.0.2.88/24 scope global dynamic eth0\n"
	press(t, w, "r")
	feed(w, stale)
	if v := plain(w); !strings.Contains(v, "10.0.2.88") {
		t.Fatalf("stale poll overwrote the refresh:\n%s", v)
	}
	// In the device form, polling goes on without leaving it
	press(t, w, "enter")
	h.Outputs["nmcli -t device show eth0"] = "GENERAL.STATE:30 (disconnected)\n"
	feed(w, netTick{p.gen})
	if v := plain(w); p.mode != netForm || !strings.Contains(v, "eth0 (disconnected)") {
		t.Fatalf("form after a poll (mode %d):\n%s", p.mode, v)
	}
}

// boxLines are the lines of the box (border included) of a plain view.
func boxLines(v string) (top int, lines []string) {
	all := strings.Split(v, "\n")
	top = -1
	for i, l := range all {
		if strings.Contains(l, "┌") {
			top = i
		}
		if top >= 0 {
			lines = append(lines, l)
			if strings.Contains(l, "└") {
				break
			}
		}
	}
	return top, lines
}

// TestSameFrame: every page (and the summary) has the button row as the
// last line before the bottom padding, 1 cell from the border, and the text
// 1 cell further in. The list pages have the same box; the others fit their
// content (smaller).
func TestSameFrame(t *testing.T) {
	for _, size := range [][2]int{{80, 25}, {120, 40}} {
		w := newWizard(fakeHost())
		w.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		top0, n0 := -1, 0
		for i := 0; i <= len(w.pages); i++ {
			show(w, i)
			v := plain(w)
			top, box := boxLines(v)
			if i == 0 {
				top0, n0 = top, len(box)
			}
			fixed := i <= pTimezone
			if fixed && (top != top0 || len(box) != n0) || !fixed && len(box) >= n0 {
				t.Errorf("%v page %d: box at %d with %d lines (lists: %d, %d):\n%s", size, i, top, len(box), top0, n0, v)
				continue
			}
			row, below := box[len(box)-3], box[len(box)-2]
			border := strings.Index(row, "│")
			want := "│ < " + applyLabel + " >"
			if i == len(w.pages) {
				want = "< Done >"
			}
			if !strings.Contains(row, want) || strings.TrimSpace(strings.Trim(strings.TrimSpace(below), "│")) != "" {
				t.Errorf("%v page %d: button row %q, below %q", size, i, row, below)
			}
			if i < len(w.pages) && !strings.HasPrefix(row[border:], want) {
				t.Errorf("%v page %d: button not 1 cell from the border: %q", size, i, row)
			}
			// The step line: text 2 cells from the border
			if step := box[2]; !strings.HasPrefix(step[strings.Index(step, "│"):], "│  Step ") && i < len(w.pages) {
				t.Errorf("%v page %d: step line %q", size, i, step)
			}
		}
	}
}

func TestDoneCentredAndFinishes(t *testing.T) {
	w := newWizard(fakeHost())
	show(w, len(w.pages))
	_, box := boxLines(plain(w))
	row := []rune(box[len(box)-3])
	s := string(row)
	in := strings.Trim(s, " ")
	in = strings.TrimSuffix(strings.TrimPrefix(in, "│"), "│")
	left := len(in) - len(strings.TrimLeft(in, " "))
	right := len(in) - len(strings.TrimRight(in, " "))
	if strings.TrimSpace(in) != "< Done >" || left-right > 1 || right-left > 1 {
		t.Errorf("Done row %q: %d left, %d right", s, left, right)
	}
	press(t, w, "enter")
	if !w.Finished() {
		t.Fatal("Enter on Done did not finish")
	}
}
