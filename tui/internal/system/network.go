package system

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// Device is an ethernet device as NetworkManager sees it.
type Device struct {
	Name  string
	MAC   string
	State string // connected, disconnected, unavailable (no cable), ...
}

// Speeds are the choices for Iface.Speed: auto-negotiation or a fixed
// speed in Mbit/s with full duplex.
var Speeds = []string{"auto", "100", "1000", "10000"}

// Iface is the configuration of one ethernet device. IPv6 stays disabled.
type Iface struct {
	Device  string
	Enabled bool
	DHCP    bool
	Address string // static: address/prefix, e.g. 192.168.1.10/24
	Gateway string // static: optional
	DNS     string // optional, comma or space separated
	Speed   string // one of Speeds
}

// DefaultIface is DHCP with auto-negotiation, the first boot's default.
func DefaultIface(dev string) Iface {
	return Iface{Device: dev, Enabled: true, DHCP: true, Speed: "auto"}
}

// splitTerse splits a line of "nmcli -t" output at the unescaped colons and
// removes the escapes ("\:" and "\\").
func splitTerse(line string) []string {
	var fields []string
	var cur strings.Builder
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == '\\' && i+1 < len(line):
			i++
			cur.WriteByte(line[i])
		case c == ':':
			fields = append(fields, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	return append(fields, cur.String())
}

// EthernetDevices lists the ethernet devices with their MAC addresses.
func EthernetDevices(h Host) ([]Device, error) {
	out, err := h.Query("nmcli", "-t", "-f", "DEVICE,TYPE,STATE", "device")
	if err != nil {
		return nil, err
	}
	var devs []Device
	for _, l := range lines(out) {
		f := splitTerse(l)
		if len(f) < 3 || f[1] != "ethernet" {
			continue
		}
		d := Device{Name: f[0], State: f[2]}
		if mac, err := h.Query("nmcli", "-t", "-f", "GENERAL.HWADDR", "device", "show", d.Name); err == nil {
			if f := splitTerse(strings.TrimSpace(mac)); len(f) == 2 {
				d.MAC = f[1]
			}
		}
		devs = append(devs, d)
	}
	return devs, nil
}

func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' })
}

// CheckIface tells what is wrong with the configuration of an interface.
func CheckIface(i Iface) error {
	if !i.Enabled {
		return nil
	}
	for _, d := range splitList(i.DNS) {
		if a, err := netip.ParseAddr(d); err != nil || !a.Is4() {
			return fmt.Errorf("DNS server %q is no IPv4 address", d)
		}
	}
	if i.DHCP {
		return nil
	}
	p, err := netip.ParsePrefix(i.Address)
	if err != nil || !p.Addr().Is4() {
		return fmt.Errorf("address: IPv4 address/prefix, e.g. 192.168.1.10/24")
	}
	if i.Gateway != "" {
		g, err := netip.ParseAddr(i.Gateway)
		if err != nil || !g.Is4() {
			return fmt.Errorf("gateway %q is no IPv4 address", i.Gateway)
		}
		if !p.Masked().Contains(g) {
			return fmt.Errorf("gateway %s is not in %s", g, p.Masked())
		}
	}
	return nil
}

// profileArgs are the nmcli settings of an interface's connection profile.
func profileArgs(i Iface) []string {
	args := []string{"connection.autoconnect", "yes", "ipv6.method", "disabled"}
	switch {
	case !i.Enabled:
		args = []string{"connection.autoconnect", "no", "ipv4.method", "disabled", "ipv6.method", "disabled"}
	case i.DHCP:
		args = append(args, "ipv4.method", "auto")
	default:
		args = append(args, "ipv4.method", "manual", "ipv4.addresses", i.Address)
		if i.Gateway != "" {
			args = append(args, "ipv4.gateway", i.Gateway)
		}
	}
	if dns := splitList(i.DNS); i.Enabled && len(dns) > 0 {
		args = append(args, "ipv4.dns", strings.Join(dns, ","))
	}
	if i.Speed == "" || i.Speed == "auto" {
		args = append(args, "802-3-ethernet.auto-negotiate", "yes", "802-3-ethernet.speed", "0")
	} else {
		args = append(args, "802-3-ethernet.auto-negotiate", "no", "802-3-ethernet.speed", i.Speed, "802-3-ethernet.duplex", "full")
	}
	return args
}

// addProfile adds the connection profile of an interface (named like the
// device) and activates it if it is enabled. An activation failure (e.g. no
// cable) is no error: DeviceStatus shows it.
func addProfile(h Host, i Iface) error {
	args := append([]string{"connection", "add", "type", "ethernet", "con-name", i.Device, "ifname", i.Device}, profileArgs(i)...)
	if err := h.Exec("", "nmcli", args...); err != nil {
		return err
	}
	if i.Enabled {
		activate(h, i.Device)
	}
	return nil
}

// activate brings the profile of dev up. Activating applies the link
// settings, which can drop the carrier for a moment, so the activation can
// fail: then, once the link is back, it tries once more. Failures are left
// to the status shown afterwards (and to autoconnect).
func activate(h Host, dev string) {
	if h.Exec("", "nmcli", "--wait", "20", "connection", "up", dev) == nil {
		return
	}
	deadline := time.Now().Add(CarrierWait)
	for {
		code, _ := deviceState(h, dev)
		if code != stateUnavailable && code != 0 {
			break
		}
		if !time.Now().Before(deadline) {
			return // no link (no cable)
		}
		time.Sleep(PollPause)
	}
	_ = h.Exec("", "nmcli", "--wait", "20", "connection", "up", dev)
}

// ethernetProfiles are the ethernet connection profiles: UUID -> name.
func ethernetProfiles(h Host) (map[string]string, error) {
	out, err := h.Query("nmcli", "-t", "-f", "UUID,TYPE,NAME", "connection", "show")
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, l := range lines(out) {
		if f := splitTerse(l); len(f) == 3 && f[1] == "802-3-ethernet" {
			m[f[0]] = f[2]
		}
	}
	return m, nil
}

// ResetEthernet replaces all ethernet connection profiles (e.g. the ones
// NetworkManager made by itself) with one per interface and activates the
// enabled ones.
func ResetEthernet(h Host, ifaces []Iface) error {
	for _, i := range ifaces {
		if err := CheckIface(i); err != nil {
			return fmt.Errorf("%s: %w", i.Device, err)
		}
	}
	profiles, err := ethernetProfiles(h)
	if err != nil {
		return err
	}
	for uuid := range profiles {
		if err := h.Exec("", "nmcli", "connection", "delete", uuid); err != nil {
			return err
		}
	}
	for _, i := range ifaces {
		if err := addProfile(h, i); err != nil {
			return err
		}
	}
	return nil
}

// ApplyIface replaces the profile of one interface and activates it.
func ApplyIface(h Host, i Iface) error {
	if err := CheckIface(i); err != nil {
		return err
	}
	profiles, err := ethernetProfiles(h)
	if err != nil {
		return err
	}
	for uuid, name := range profiles {
		if name == i.Device {
			if err := h.Exec("", "nmcli", "connection", "delete", uuid); err != nil {
				return err
			}
		}
	}
	return addProfile(h, i)
}

// DevStatus is what a device got: addresses, gateway, and whether the
// gateway answers.
type DevStatus struct {
	State     string // NetworkManager's device state
	Addresses []string
	Gateway   string
	GatewayOK bool
}

// NetworkManager device states (GENERAL.STATE, the number before the text)
const (
	stateUnavailable  = 20 // no carrier
	stateDisconnected = 30
	statePrepare      = 40 // 40..90: activating
	stateActivated    = 100
)

// deviceState is the state of dev: the code, and the text without it
// ("connected", "connecting (getting IP configuration)"); 0 when unknown.
// The code decides, as the text may be translated. It reads all of
// "nmcli -t device show", which needs no field names.
func deviceState(h Host, dev string) (int, string) {
	out, err := h.Query("nmcli", "-t", "device", "show", dev)
	if err != nil {
		return 0, ""
	}
	for _, l := range lines(out) {
		if f := splitTerse(l); len(f) == 2 && f[0] == "GENERAL.STATE" {
			// "100 (connected)", "70 (connecting (getting IP configuration))"
			v := strings.TrimSpace(f[1])
			code := 0
			if n, _, ok := strings.Cut(v, " "); ok {
				code, _ = strconv.Atoi(n)
			}
			if i := strings.Index(v, "("); i >= 0 && strings.HasSuffix(v, ")") {
				v = v[i+1 : len(v)-1]
			}
			return code, v
		}
	}
	return 0, ""
}

// deviceAddresses are the global IPv4 addresses and the default gateway of a
// device, as the kernel has them (also when NetworkManager's view lags).
func deviceAddresses(h Host, dev string) (addrs []string, gateway string) {
	// "2: eth0    inet 10.0.2.15/24 brd 10.0.2.255 scope global dynamic eth0 ..."
	if out, err := h.Query("ip", "-4", "-o", "addr", "show", "dev", dev, "scope", "global"); err == nil {
		for _, l := range lines(out) {
			f := strings.Fields(l)
			for i := 0; i+1 < len(f); i++ {
				if f[i] == "inet" {
					addrs = append(addrs, f[i+1])
					break
				}
			}
		}
	}
	// "default via 10.0.2.2 proto dhcp src 10.0.2.15 metric 100"
	if out, err := h.Query("ip", "-4", "route", "show", "default", "dev", dev); err == nil {
		for _, l := range lines(out) {
			f := strings.Fields(l)
			if len(f) >= 3 && f[0] == "default" && f[1] == "via" {
				gateway = f[2]
				break
			}
		}
	}
	return addrs, gateway
}

// DeviceStatus reads a device's state, IPv4 addresses and gateway, and pings
// the gateway through it (up to three times). With wait > 0 it waits up to
// that long for an address (a DHCP lease after activating the device), as
// long as NetworkManager is still getting one (not for a device without
// cable).
func DeviceStatus(h Host, dev string, wait time.Duration) DevStatus {
	var s DevStatus
	start := time.Now()
	deadline := start.Add(wait)
	for {
		var code int
		code, s.State = deviceState(h, dev)
		s.Addresses, s.Gateway = deviceAddresses(h, dev)
		getting := code >= statePrepare && code <= stateActivated
		// Right after an apply, the link may be down for a moment (link
		// settings applied) until autoconnect starts again: wait a little,
		// but not for a cable that isn't there.
		if (code == stateUnavailable || code == stateDisconnected) && wait > 0 && time.Since(start) < CarrierWait {
			getting = true
		}
		if len(s.Addresses) > 0 || !getting || !time.Now().Before(deadline) {
			break
		}
		time.Sleep(PollPause)
	}
	if s.Gateway != "" {
		for try := 0; try < 3 && !s.GatewayOK; try++ {
			if _, err := h.Query("ping", "-c", "1", "-W", "2", "-I", dev, s.Gateway); err == nil {
				s.GatewayOK = true
			} else {
				time.Sleep(PingPause)
			}
		}
	}
	return s
}

// PingPause is the wait between gateway pings, PollPause between looks for
// an address, CarrierWait how long a link may be down after an apply
// (shorter in tests).
var (
	PingPause   = time.Second
	PollPause   = time.Second
	CarrierWait = 10 * time.Second
)

// DHCPWait is how long to wait for a DHCP lease after activating a device.
const DHCPWait = 30 * time.Second
