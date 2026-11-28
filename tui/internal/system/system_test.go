package system

import (
	"errors"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

func want(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("changes:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestLocaleKeymapTimezone(t *testing.T) {
	f := &Fake{}
	if err := SetKeymap(f, "de-nodeadkeys"); err != nil {
		t.Fatal(err)
	}
	if err := SetLocale(f, "de_DE.UTF-8"); err != nil {
		t.Fatal(err)
	}
	if err := SetTimezone(f, "Europe/Berlin"); err != nil {
		t.Fatal(err)
	}
	want(t, f.Changes(), []string{
		"write /etc/vconsole.conf 644",
		"systemctl restart systemd-vconsole-setup.service",
		"write /etc/locale.conf 644",
		"systemctl set-environment LANG=de_DE.UTF-8",
		"ln -sf ../usr/share/zoneinfo/Europe/Berlin /etc/localtime",
	})
	if f.Files[VConsoleConf] != "KEYMAP=de-nodeadkeys\n" || f.Files[LocaleConf] != "LANG=de_DE.UTF-8\n" {
		t.Errorf("files: %q", f.Files)
	}
	for _, bad := range []string{"../etc/passwd", "Europe/../../x", "a b"} {
		if SetTimezone(f, bad) == nil {
			t.Errorf("SetTimezone(%q) accepted", bad)
		}
	}
}

func TestCreateAdmin(t *testing.T) {
	f := &Fake{}
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIexample admin@laptop"
	if err := CreateAdmin(f, Admin{Name: "admin", Password: "s3cret", SSHKey: "  " + key + " \n"}); err != nil {
		t.Fatal(err)
	}
	want(t, f.Changes(), []string{
		"mkdir /home 755",
		"useradd --create-home --user-group --groups wheel --shell /bin/bash admin",
		"chpasswd",
		"mkdir /home/admin/.ssh 700, owner admin",
		"write /home/admin/.ssh/authorized_keys 600, owner admin",
		"usermod --password '!*' root",
	})
	if f.Stdin["chpasswd"] != "admin:s3cret\n" {
		t.Errorf("chpasswd stdin %q", f.Stdin["chpasswd"])
	}
	if f.Files["/home/admin/.ssh/authorized_keys"] != key+"\n" {
		t.Errorf("authorized_keys %q", f.Files["/home/admin/.ssh/authorized_keys"])
	}
}

func TestCreateAdminAgainAndFailure(t *testing.T) {
	// The user exists already (created before going back): only the password
	f := &Fake{Outputs: map[string]string{"getent passwd admin": "admin:x:1000:1000::/home/admin:/bin/bash\n"}}
	if err := CreateAdmin(f, Admin{Name: "admin", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	want(t, f.Changes(), []string{"chpasswd", "usermod --password '!*' root"})

	// useradd fails: root must stay as it is
	f = &Fake{Fail: map[string]error{"useradd --create-home --user-group --groups wheel --shell /bin/bash bob": errTest}}
	if err := CreateAdmin(f, Admin{Name: "bob", Password: "pw"}); err == nil {
		t.Fatal("no error")
	}
	for _, c := range f.Changes() {
		if strings.HasPrefix(c, "usermod") {
			t.Errorf("root locked after a failed useradd")
		}
	}
}

var errTest = &testError{}

type testError struct{}

func (*testError) Error() string { return "test failure" }

func TestChecks(t *testing.T) {
	f := &Fake{Outputs: map[string]string{"getent passwd taken": "taken:x:1001"}}
	for name, ok := range map[string]bool{"admin": true, "root": false, "Admin": false, "": false, "taken": false, "9x": false, "a_b-c": true} {
		if got := CheckUserName(f, name, "") == nil; got != ok {
			t.Errorf("CheckUserName(%q) ok=%v, want %v", name, got, ok)
		}
	}
	if CheckUserName(f, "taken", "taken") != nil {
		t.Error("a user this program created must be accepted again")
	}
	for key, ok := range map[string]bool{"": true, "ssh-rsa AAAAB3": true, "ecdsa-sha2-nistp256 AAAA x": true, "sk-ssh-ed25519@openssh.com AAAA": true, "AAAA": false, "foo AAAA": false} {
		if got := CheckSSHKey(key) == nil; got != ok {
			t.Errorf("CheckSSHKey(%q) ok=%v, want %v", key, got, ok)
		}
	}
	for name, ok := range map[string]bool{"node1": true, "node1.example.com": true, "-bad": false, "a_b": false, "": false} {
		if got := CheckHostname(name) == nil; got != ok {
			t.Errorf("CheckHostname(%q) ok=%v, want %v", name, got, ok)
		}
	}
	for _, c := range []struct {
		i  Iface
		ok bool
	}{
		{DefaultIface("eth0"), true},
		{Iface{Enabled: true, Address: "192.168.1.10/24", Gateway: "192.168.1.1", DNS: "1.1.1.1, 9.9.9.9"}, true},
		{Iface{Enabled: true, Address: "192.168.1.10"}, false},
		{Iface{Enabled: true, Address: "192.168.1.10/24", Gateway: "10.0.0.1"}, false},
		{Iface{Enabled: true, DHCP: true, DNS: "fe80::1"}, false},
		{Iface{Enabled: false, Address: "junk"}, true},
		// IPv6
		{Iface{Enabled: true, DHCP: true, IPv6: "off", Address6: "junk", DNS6: "junk"}, true},
		{Iface{Enabled: true, DHCP: true, IPv6: "auto", DNS6: "2001:db8::53, fd00::53"}, true},
		{Iface{Enabled: true, DHCP: true, IPv6: "dhcp"}, true},
		{Iface{Enabled: true, DHCP: true, IPv6: "auto", DNS6: "9.9.9.9"}, false},
		{Iface{Enabled: true, DHCP: true, IPv6: "auto", DNS6: "::ffff:9.9.9.9"}, false},
		{Iface{Enabled: true, DHCP: true, IPv6: "static"}, false},
		{Iface{Enabled: true, DHCP: true, IPv6: "manual", Address6: "2001:db8::10/64", Gateway6: "fe80::1", DNS6: "2001:db8::53"}, true},
		{Iface{Enabled: true, DHCP: true, IPv6: "manual", Address6: "2001:db8::10/64", Gateway6: "2001:db8::1"}, true},
		{Iface{Enabled: true, DHCP: true, IPv6: "manual", Address6: "2001:db8::10/64"}, true},
		{Iface{Enabled: true, DHCP: true, IPv6: "manual", Address6: "2001:db8::10"}, false},
		{Iface{Enabled: true, DHCP: true, IPv6: "manual", Address6: "192.168.1.10/24"}, false},
		{Iface{Enabled: true, DHCP: true, IPv6: "manual", Address6: "fe80::10/64"}, false},
		{Iface{Enabled: true, DHCP: true, IPv6: "manual", Address6: "ff02::1/64"}, false},
		{Iface{Enabled: true, DHCP: true, IPv6: "manual", Address6: "::1/128"}, false},
		{Iface{Enabled: true, DHCP: true, IPv6: "manual", Address6: "2001:db8::10/64", Gateway6: "2001:db8:1::1"}, false},
		{Iface{Enabled: true, DHCP: true, IPv6: "manual", Address6: "2001:db8::10/64", Gateway6: "fe80::1%eth0"}, false},
		{Iface{Enabled: true, DHCP: true, IPv6: "manual", Address6: "2001:db8::10/64", Gateway6: "10.0.0.1"}, false},
	} {
		if got := CheckIface(c.i) == nil; got != c.ok {
			t.Errorf("CheckIface(%+v) ok=%v, want %v", c.i, got, c.ok)
		}
	}
}

func TestSplitTerse(t *testing.T) {
	got := splitTerse(`GENERAL.HWADDR:52\:54\:00\:12\:34\:56`)
	if !reflect.DeepEqual(got, []string{"GENERAL.HWADDR", "52:54:00:12:34:56"}) {
		t.Errorf("%q", got)
	}
	got = splitTerse(`a\\b:c`)
	if !reflect.DeepEqual(got, []string{`a\b`, "c"}) {
		t.Errorf("%q", got)
	}
}

func netFake() *Fake {
	return &Fake{Outputs: map[string]string{
		"nmcli -t -f DEVICE,TYPE,STATE device":        "eth0:ethernet:connected\nlo:loopback:connected (externally)\neth1:ethernet:unavailable\nwlan0:wifi:disconnected\n",
		"nmcli -t -f GENERAL.HWADDR device show eth0": `GENERAL.HWADDR:52\:54\:00\:12\:34\:56` + "\n",
		"nmcli -t -f GENERAL.HWADDR device show eth1": `GENERAL.HWADDR:52\:54\:00\:AB\:CD\:EF` + "\n",
		"nmcli -t -f UUID,TYPE,NAME connection show":  "11111111-0000-4000-8000-000000000001:802-3-ethernet:Wired connection 1\n22222222-0000-4000-8000-000000000002:loopback:lo\n33333333-0000-4000-8000-000000000003:802-3-ethernet:eth1\n",
		// nmcli lags behind (no IP4 lines yet): the addresses come from the kernel
		"nmcli -t device show eth0":                "GENERAL.DEVICE:eth0\nGENERAL.HWADDR:52\\:54\\:00\\:12\\:34\\:56\nGENERAL.STATE:100 (connected)\nIP4.GATEWAY:\n",
		"nmcli -t device show eth1":                "GENERAL.DEVICE:eth1\nGENERAL.STATE:20 (unavailable)\n",
		"ip -4 -o addr show dev eth0 scope global": "2: eth0    inet 192.168.1.10/24 brd 192.168.1.255 scope global dynamic noprefixroute eth0\\       valid_lft 86313sec preferred_lft 86313sec\n2: eth0    inet 10.1.1.1/8 scope global eth0\\       valid_lft forever preferred_lft forever\n",
		"ip -4 route show default dev eth0":        "default via 192.168.1.1 proto dhcp src 192.168.1.10 metric 100\n",
		"ip -4 -o addr show dev eth1 scope global": "",
		"ip -4 route show default dev eth1":        "",
		"ping -c 1 -W 2 -I eth0 192.168.1.1":       "1 packets transmitted, 1 received\n",
	}}
}

func TestEthernetDevices(t *testing.T) {
	devs, err := EthernetDevices(netFake())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(devs, []Device{
		{Name: "eth0", MAC: "52:54:00:12:34:56", State: "connected"},
		{Name: "eth1", MAC: "52:54:00:AB:CD:EF", State: "unavailable"},
	}) {
		t.Errorf("%+v", devs)
	}
}

const eth0Static = "nmcli connection add type ethernet con-name eth0 ifname eth0 connection.autoconnect yes ipv4.method manual ipv4.addresses 192.168.1.10/24 ipv4.gateway 192.168.1.1 ipv4.dns 1.1.1.1,9.9.9.9 ipv6.method disabled 802-3-ethernet.auto-negotiate no 802-3-ethernet.speed 1000 802-3-ethernet.duplex full"

func TestResetEthernet(t *testing.T) {
	f := netFake()
	err := ResetEthernet(f, []Iface{
		{Device: "eth0", Enabled: true, Address: "192.168.1.10/24", Gateway: "192.168.1.1", DNS: "1.1.1.1 9.9.9.9", Speed: "1000"},
		DefaultIface("eth1"),
		{Device: "eth2", Enabled: false},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := f.Changes()
	if len(got) != 7 {
		t.Fatalf("changes: %q", got)
	}
	// both ethernet profiles go (map order), the loopback stays
	deleted := got[0] + "\n" + got[1]
	if !strings.Contains(deleted, "delete 11111111") || !strings.Contains(deleted, "delete 33333333") {
		t.Errorf("deleted: %q", deleted)
	}
	want(t, got[2:], []string{
		eth0Static,
		"nmcli --wait 20 connection up eth0",
		"nmcli connection add type ethernet con-name eth1 ifname eth1 connection.autoconnect yes ipv4.method auto ipv6.method disabled 802-3-ethernet.auto-negotiate yes 802-3-ethernet.speed 0",
		"nmcli --wait 20 connection up eth1",
		"nmcli connection add type ethernet con-name eth2 ifname eth2 connection.autoconnect no ipv4.method disabled ipv6.method disabled 802-3-ethernet.auto-negotiate yes 802-3-ethernet.speed 0",
	})
	// An invalid interface changes nothing
	f = netFake()
	if ResetEthernet(f, []Iface{{Device: "eth0", Enabled: true, Address: "x"}}) == nil || len(f.Changes()) != 0 {
		t.Errorf("invalid config applied: %v", f.Changes())
	}
}

func TestApplyIface(t *testing.T) {
	f := netFake()
	err := ApplyIface(f, Iface{Device: "eth1", Enabled: true, Address: "192.168.1.10/24", Gateway: "192.168.1.1", DNS: "1.1.1.1 9.9.9.9", Speed: "1000"})
	if err != nil {
		t.Fatal(err)
	}
	want(t, f.Changes(), []string{
		"nmcli connection delete 33333333-0000-4000-8000-000000000003",
		strings.ReplaceAll(eth0Static, "eth0", "eth1"),
		"nmcli --wait 20 connection up eth1",
	})
}

func TestProfileIPv6(t *testing.T) {
	base := DefaultIface("eth0")
	for _, c := range []struct {
		i    Iface
		want string
	}{
		{Iface{IPv6: ""}, "ipv4.method auto ipv6.method disabled 802-3"},
		{Iface{IPv6: "off", DNS6: "2001:db8::53"}, "ipv4.method auto ipv6.method disabled 802-3"},
		{Iface{IPv6: "auto"}, "ipv4.method auto ipv6.method auto 802-3"},
		{Iface{IPv6: "dhcp", DNS6: "2001:db8::53 fd00::53"}, "ipv4.method auto ipv6.method dhcp ipv6.dns 2001:db8::53,fd00::53 802-3"},
		{Iface{IPv6: "manual", Address6: "2001:db8::10/64", Gateway6: "fe80::1", DNS6: "2001:db8::53"}, "ipv4.method auto ipv6.method manual ipv6.addresses 2001:db8::10/64 ipv6.gateway fe80::1 ipv6.dns 2001:db8::53 802-3"},
		{Iface{IPv6: "manual", Address6: "2001:db8::10/64"}, "ipv6.method manual ipv6.addresses 2001:db8::10/64 802-3"},
	} {
		i := base
		i.IPv6, i.Address6, i.Gateway6, i.DNS6 = c.i.IPv6, c.i.Address6, c.i.Gateway6, c.i.DNS6
		f := netFake()
		if err := ApplyIface(f, i); err != nil {
			t.Fatalf("%+v: %v", i, err)
		}
		if log := strings.Join(f.Changes(), "\n"); !strings.Contains(log, c.want) {
			t.Errorf("%+v:\n%s\nwant %q", c.i, log, c.want)
		}
	}
	// A disabled device has IPv6 disabled, whatever its method
	if got := strings.Join(profileArgs(Iface{IPv6: "auto"}), " "); got != "connection.autoconnect no ipv4.method disabled ipv6.method disabled 802-3-ethernet.auto-negotiate yes 802-3-ethernet.speed 0" {
		t.Errorf("disabled: %s", got)
	}
}

func TestDeviceStatus(t *testing.T) {
	PingPause, PollPause = time.Millisecond, time.Millisecond
	s := DeviceStatus(netFake(), "eth0", 0, false)
	if !reflect.DeepEqual(s, DevStatus{State: "connected", Addresses: []string{"192.168.1.10/24", "10.1.1.1/8"}, Gateway: "192.168.1.1", GatewayOK: true}) {
		t.Errorf("%+v", s)
	}
	if s := DeviceStatus(netFake(), "eth1", 0, false); s.State != "unavailable" || s.Gateway != "" || len(s.Addresses) != 0 {
		t.Errorf("eth1: %+v", s)
	}
	f := netFake()
	delete(f.Outputs, "ping -c 1 -W 2 -I eth0 192.168.1.1")
	if s := DeviceStatus(f, "eth0", 0, false); s.GatewayOK {
		t.Error("gateway OK without an answer")
	}
	for _, c := range f.Changes() {
		t.Errorf("status read changed something: %s", c)
	}
}

// recorder logs the queries of a Fake.
type recorder struct {
	*Fake
	queries []string
}

func (r *recorder) Query(name string, args ...string) (string, error) {
	r.queries = append(r.queries, CommandLine(name, args...))
	return r.Fake.Query(name, args...)
}

func TestDeviceStatusIPv6(t *testing.T) {
	PingPause = time.Millisecond
	f := netFake()
	f.Outputs["ip -6 -o addr show dev eth0"] = "" +
		"2: eth0    inet6 2001:db8::5054:ff:fe12:3456/64 scope global dynamic mngtmpaddr noprefixroute \\       valid_lft 86393sec preferred_lft 14393sec\n" +
		"2: eth0    inet6 2001:db8::1234:5678:9abc:def0/64 scope global temporary dynamic \\       valid_lft 86393sec preferred_lft 14393sec\n" +
		"2: eth0    inet6 2001:db8::99/64 scope global tentative \\       valid_lft forever preferred_lft forever\n" +
		"2: eth0    inet6 fec0::5054:ff:fe12:3456/64 scope site dynamic mngtmpaddr \\       valid_lft 86393sec preferred_lft 14393sec\n" +
		"2: eth0    inet6 fe80::5054:ff:fe12:3456/64 scope link noprefixroute \\       valid_lft forever preferred_lft forever\n"
	f.Outputs["ip -6 route show default dev eth0"] = "default via fe80::2 proto ra metric 100 expires 1798sec pref medium\n"
	f.Outputs["ping -c 1 -W 2 -I eth0 fe80::2"] = "1 received\n"
	s := DeviceStatus(f, "eth0", 0, true)
	if !reflect.DeepEqual(s.Addresses6, []string{"2001:db8::5054:ff:fe12:3456/64", "fec0::5054:ff:fe12:3456/64"}) || s.Gateway6 != "fe80::2" || !s.Gateway6OK {
		t.Errorf("%+v", s)
	}
	if len(s.Addresses) != 2 || !s.GatewayOK {
		t.Errorf("IPv4 lost: %+v", s)
	}
	delete(f.Outputs, "ping -c 1 -W 2 -I eth0 fe80::2")
	if s := DeviceStatus(f, "eth0", 0, true); s.Gateway6OK || s.Gateway6 != "fe80::2" {
		t.Errorf("IPv6 gateway without an answer: %+v", s)
	}
	// IPv6 off: no IPv6 queries
	r := &recorder{Fake: f}
	if s := DeviceStatus(r, "eth0", 0, false); len(s.Addresses6) != 0 || s.Gateway6 != "" {
		t.Errorf("IPv6 read with IPv6 off: %+v", s)
	}
	for _, q := range r.queries {
		if strings.Contains(q, "-6") {
			t.Errorf("IPv6 query with IPv6 off: %s", q)
		}
	}
}

// A DHCP lease that arrives while waiting
type leaseHost struct {
	*Fake
	looks int
}

func (l *leaseHost) Query(name string, args ...string) (string, error) {
	switch CommandLine(name, args...) {
	case "nmcli -t device show eth1":
		if l.looks < 3 {
			return "GENERAL.STATE:70 (connecting (getting IP configuration))\n", nil
		}
		return "GENERAL.STATE:100 (connected)\n", nil
	case "ip -4 -o addr show dev eth1 scope global":
		l.looks++
		if l.looks < 3 {
			return "", nil
		}
		return "3: eth1    inet 172.16.0.5/16 scope global dynamic eth1\n", nil
	}
	return l.Fake.Query(name, args...)
}

func TestDeviceStatusWaitsForLease(t *testing.T) {
	PollPause = time.Millisecond
	l := &leaseHost{Fake: netFake()}
	s := DeviceStatus(l, "eth1", time.Second, false)
	if l.looks != 3 || len(s.Addresses) != 1 || s.Addresses[0] != "172.16.0.5/16" {
		t.Errorf("looks %d, status %+v", l.looks, s)
	}
	// No wait: one look
	l = &leaseHost{Fake: netFake()}
	if s := DeviceStatus(l, "eth1", 0, false); l.looks != 1 || len(s.Addresses) != 0 {
		t.Errorf("looks %d, status %+v", l.looks, s)
	}
	// No cable: waits only CarrierWait (the link may come back after an apply)
	CarrierWait = 50 * time.Millisecond
	start := time.Now()
	if s := DeviceStatus(netFake(), "eth1", 10*time.Second, false); s.State != "unavailable" || time.Since(start) > time.Second {
		t.Errorf("waited %v for a device without cable: %+v", time.Since(start), s)
	}
	// Without a wait (refresh), not at all
	start = time.Now()
	if DeviceStatus(netFake(), "eth1", 0, false); time.Since(start) > 20*time.Millisecond {
		t.Errorf("waited %v without a wait", time.Since(start))
	}
}

// linkDrop is a device whose link goes down while the profile is
// activated (link settings applied): the first "up" fails, the device is
// unavailable for a few looks, then gets its lease.
type linkDrop struct {
	*Fake
	ups, looks int
}

const upEth0 = "nmcli --wait 20 connection up eth0"

func (l *linkDrop) Exec(stdin, name string, args ...string) error {
	if CommandLine(name, args...) == upEth0 {
		l.ups++
		if l.ups == 1 {
			l.Fake.Exec(stdin, name, args...)
			return errors.New("Error: Connection activation failed: carrier changed")
		}
	}
	return l.Fake.Exec(stdin, name, args...)
}

func (l *linkDrop) Query(name string, args ...string) (string, error) {
	switch CommandLine(name, args...) {
	case "nmcli -t device show eth0":
		l.looks++
		switch {
		case l.ups < 2 && l.looks < 3:
			return "GENERAL.STATE:20 (unavailable)\n", nil
		case l.ups < 2:
			return "GENERAL.STATE:30 (disconnected)\n", nil
		}
		return "GENERAL.STATE:100 (connected)\n", nil
	case "ip -4 -o addr show dev eth0 scope global":
		if l.ups < 2 {
			return "", nil
		}
	}
	return l.Fake.Query(name, args...)
}

func TestApplyRetriesAfterLinkDrop(t *testing.T) {
	PollPause, CarrierWait = time.Millisecond, time.Second
	l := &linkDrop{Fake: netFake()}
	if err := ApplyIface(l, DefaultIface("eth0")); err != nil {
		t.Fatal(err)
	}
	if l.ups != 2 || l.looks != 3 {
		t.Fatalf("ups %d, looks %d; want a second up once the link is back", l.ups, l.looks)
	}
	if s := DeviceStatus(l, "eth0", time.Second, false); s.State != "connected" || len(s.Addresses) == 0 {
		t.Errorf("status %+v", s)
	}
	// Without a cable: one more try is pointless, give up after CarrierWait
	CarrierWait = 30 * time.Millisecond
	f := netFake()
	f.Fail = map[string]error{"nmcli --wait 20 connection up eth1": errors.New("no carrier")}
	start := time.Now()
	if err := ApplyIface(f, DefaultIface("eth1")); err != nil {
		t.Fatal(err)
	}
	ups := strings.Count(strings.Join(f.Log, "\n"), "connection up eth1")
	if ups != 1 || time.Since(start) > time.Second {
		t.Errorf("%d ups in %v without a cable", ups, time.Since(start))
	}
}

func TestNames(t *testing.T) {
	f := &Fake{Files: map[string]string{
		KeymapNamesFile: "de\tGerman\nde-nodeadkeys\tGerman (no dead keys)\n",
		LocaleNamesFile: "de_DE.UTF-8\tDeutsch (Deutschland)\tGerman Germany\n",
		ISO3166Tab:      "# comment\nAU\tAustralia\nBE\tBelgium\nIN\tIndia\n",
		ZoneTab:         "# comment\nAU\t-2728+15302\tAustralia/Brisbane\tQueensland (most areas)\nBE\t+5050+00420\tEurope/Brussels\nIN\t+2232+08822\tAsia/Kolkata\n",
		TzdataZi:        "Z Asia/Kolkata 5:53:28 - LMT 1854 Jun 28\nL Asia/Kolkata Asia/Calcutta\nL Etc/UTC UTC\n",
	}}
	if n := KeymapNames(f)["de-nodeadkeys"]; n.Label != "German (no dead keys)" {
		t.Errorf("keymap %+v", n)
	}
	if n := LocaleNames(f)["de_DE.UTF-8"]; n.Label != "Deutsch (Deutschland)" || n.Keywords != "German Germany" {
		t.Errorf("locale %+v", n)
	}
	tz := TimezoneNames(f)
	for zone, label := range map[string]string{
		"Australia/Brisbane": "Australia, Queensland (most areas)",
		"Europe/Brussels":    "Belgium",
		"Asia/Calcutta":      "India (same as Asia/Kolkata)",
		"UTC":                "same as Etc/UTC",
	} {
		if tz[zone].Label != label {
			t.Errorf("%s: %q, want %q", zone, tz[zone].Label, label)
		}
	}
	if TimezoneLabel("Etc/GMT+5") == "" {
		t.Error("Etc zones need a label")
	}
}

func TestNTP(t *testing.T) {
	f := &Fake{}
	if err := SetNTPServer(f, "ntp.example.com"); err != nil {
		t.Fatal(err)
	}
	want(t, f.Changes(), []string{
		"write /etc/systemd/timesyncd.conf.d/ntp.conf 644",
		"systemctl enable systemd-timesyncd.service",
		"systemctl restart systemd-timesyncd.service",
	})
	if f.Files[NTPConf] != "[Time]\nNTP=ntp.example.com\n" {
		t.Errorf("ntp.conf %q", f.Files[NTPConf])
	}
}

// sntpServer answers like an NTP server (mode 4) if good, else with junk.
func sntpServer(t *testing.T, good bool) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 64)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if n < 48 {
				continue
			}
			resp := make([]byte, 48)
			resp[0] = 0x1c // LI 0, VN 3, mode 4
			if !good {
				resp = []byte("nope")
			}
			pc.WriteTo(resp, addr)
		}
	}()
	return pc.LocalAddr().String()
}

func TestSNTPRequest(t *testing.T) {
	if err := sntpRequest(sntpServer(t, true), time.Second); err != nil {
		t.Errorf("good server: %v", err)
	}
	if err := sntpRequest(sntpServer(t, false), time.Second); err == nil {
		t.Error("junk answer accepted")
	}
	// Nothing listens: a timeout (or refused)
	pc, _ := net.ListenPacket("udp", "127.0.0.1:0")
	addr := pc.LocalAddr().String()
	pc.Close()
	if err := sntpRequest(addr, 200*time.Millisecond); err == nil {
		t.Error("no server, but no error")
	}
}

func TestDryRun(t *testing.T) {
	d := &DryRun{Canned: map[string]string{"nmcli-does-not-exist -x": "canned", "echo real": "canned too"}}
	if out, err := d.Query("echo", "real"); err != nil || out != "canned too" {
		t.Errorf("canned query of an existing command: %q %v", out, err)
	}
	if out, err := d.Query("nmcli-does-not-exist", "-x"); err != nil || out != "canned" {
		t.Errorf("canned query: %q %v", out, err)
	}
	if err := CreateAdmin(d, Admin{Name: "nobody-here-xyz", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	c := d.Changes()
	if len(c) == 0 || !strings.Contains(strings.Join(c, "\n"), "chpasswd   (with input on stdin)") {
		t.Errorf("changes: %q", c)
	}
	if strings.Contains(strings.Join(c, "\n"), "pw") {
		t.Errorf("the password shows up in the dry-run log: %q", c)
	}
}
