package config

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"mcos/tui/internal/system"
	"mcos/tui/internal/theme"
)

type netMode int

const (
	netOverview netMode = iota // the devices with their state, Continue
	netForm                    // one device
)

// Fields of the device form
const (
	nfEnabled = iota
	nfMethod
	nfAddress
	nfGateway
	nfDNS
	nfSpeed
	nfApply // the button
	netFormFields
)

// networkPage shows the ethernet devices with what they got (addresses,
// gateway check) and configures each: on/off, DHCP or static IPv4, DNS,
// speed/duplex (nmcli under the hood). When it is first shown, it gives all
// devices the default (DHCP) profile.
type networkPage struct {
	h       system.Host
	devices []system.Device
	ifaces  []system.Iface
	status  map[string]system.DevStatus
	loadErr error
	setUp   bool // the default profiles are in place

	mode  netMode
	focus int // overview: 0..n-1 devices, n Continue
	busy  string
	err   error

	// form state
	edit    int // device index
	form    system.Iface
	fFocus  int
	fInputs [netFormFields]textinput.Model // address, gateway, DNS
}

// NewNetworkPage configures the ethernet devices.
func NewNetworkPage() Page { return &networkPage{} }

func (p *networkPage) Title() string { return "Network" }

func (p *networkPage) Load(h system.Host) {
	p.h = h
	p.devices, p.loadErr = system.EthernetDevices(h)
	p.ifaces = nil
	for _, d := range p.devices {
		p.ifaces = append(p.ifaces, system.DefaultIface(d.Name))
	}
	p.status = map[string]system.DevStatus{}
	for i := nfAddress; i <= nfDNS; i++ {
		p.fInputs[i] = newInput(map[int]string{
			nfAddress: "192.168.1.10/24", nfGateway: "192.168.1.1", nfDNS: "optional, e.g. 192.168.1.1, 9.9.9.9",
		}[i], 128)
	}
}

type netRefresh struct {
	devices []system.Device
	status  map[string]system.DevStatus
}

// refresh reads the devices and their status (after applying something).
// After an apply (wait) it gives the DHCP devices time for their lease.
func refresh(h system.Host, ifaces []system.Iface, wait bool) (netRefresh, error) {
	devs, err := system.EthernetDevices(h)
	if err != nil {
		return netRefresh{}, err
	}
	st := map[string]system.DevStatus{}
	for _, i := range ifaces {
		if !i.Enabled {
			continue
		}
		var d time.Duration
		if wait && i.DHCP {
			d = system.DHCPWait
		}
		st[i.Device] = system.DeviceStatus(h, i.Device, d)
	}
	return netRefresh{devs, st}, nil
}

// run applies f (if any) off the UI loop, then reads the status again.
func (p *networkPage) run(busy string, f func() error) tea.Cmd {
	p.busy, p.err = busy, nil
	h, ifaces := p.h, append([]system.Iface(nil), p.ifaces...)
	return applyCmd(func() (any, error) {
		if f != nil {
			if err := f(); err != nil {
				return nil, err
			}
		}
		return refresh(h, ifaces, f != nil)
	})
}

// Enter gives the devices their default profiles the first time.
func (p *networkPage) Enter() tea.Cmd {
	if p.setUp || p.loadErr != nil || len(p.devices) == 0 {
		return nil
	}
	h, ifaces := p.h, append([]system.Iface(nil), p.ifaces...)
	return p.run("Setting up the network devices (DHCP), waiting for the addresses...", func() error {
		return system.ResetEthernet(h, ifaces)
	})
}

func (p *networkPage) continueItem() int { return len(p.devices) }

func (p *networkPage) setFormFocus(i int) tea.Cmd {
	p.fFocus = i
	var cmd tea.Cmd
	for j := nfAddress; j <= nfDNS; j++ {
		if j == i {
			cmd = p.fInputs[j].Focus()
		} else {
			p.fInputs[j].Blur()
		}
	}
	return cmd
}

func (p *networkPage) openForm(i int) tea.Cmd {
	p.mode, p.edit, p.form, p.err = netForm, i, p.ifaces[i], nil
	p.fInputs[nfAddress].SetValue(p.form.Address)
	p.fInputs[nfGateway].SetValue(p.form.Gateway)
	p.fInputs[nfDNS].SetValue(p.form.DNS)
	return p.setFormFocus(nfEnabled)
}

func (p *networkPage) formValue() system.Iface {
	f := p.form
	f.Address = strings.TrimSpace(p.fInputs[nfAddress].Value())
	f.Gateway = strings.TrimSpace(p.fInputs[nfGateway].Value())
	f.DNS = strings.TrimSpace(p.fInputs[nfDNS].Value())
	return f
}

// fieldShown tells whether a form field applies (the static ones only for
// static configuration, nothing but "enabled" for a disabled device).
func (p *networkPage) fieldShown(i int) bool {
	switch {
	case i == nfEnabled || i == nfApply:
		return true
	case !p.form.Enabled:
		return false
	case i == nfAddress || i == nfGateway:
		return !p.form.DHCP
	}
	return true
}

func (p *networkPage) moveForm(step int) tea.Cmd {
	i := p.fFocus
	for {
		i = (i + step + netFormFields) % netFormFields
		if p.fieldShown(i) {
			return p.setFormFocus(i)
		}
	}
}

func (p *networkPage) Update(msg tea.Msg) (Page, tea.Cmd) {
	switch msg := msg.(type) {
	case appliedMsg:
		p.busy = ""
		if msg.err != nil {
			p.err = msg.err
			return p, nil
		}
		r := msg.data.(netRefresh)
		p.setUp = true
		p.status = r.status
		for i := range p.devices {
			for _, d := range r.devices {
				if d.Name == p.devices[i].Name {
					p.devices[i].State = d.State
				}
			}
		}
		p.mode = netOverview
		return p, nil
	case tea.KeyPressMsg:
		if p.busy != "" {
			return p, nil
		}
		if p.mode == netForm {
			return p.updateForm(msg)
		}
		return p.updateOverview(msg)
	default:
		var cmd tea.Cmd
		if p.mode == netForm && p.fFocus >= nfAddress && p.fFocus <= nfDNS {
			p.fInputs[p.fFocus], cmd = p.fInputs[p.fFocus].Update(msg)
		}
		return p, cmd
	}
}

func (p *networkPage) updateOverview(msg tea.KeyPressMsg) (Page, tea.Cmd) {
	n := p.continueItem() + 1
	switch msg.String() {
	case "esc":
		return p, back
	case "tab", "down":
		p.focus = (p.focus + 1) % n
	case "shift+tab", "up":
		p.focus = (p.focus + n - 1) % n
	case "r":
		return p, p.run("Reading the network status...", nil)
	case "enter":
		if p.focus < p.continueItem() {
			return p, p.openForm(p.focus)
		}
		return p, done
	}
	return p, nil
}

func cycle(list []string, cur string, step int) string {
	for i, v := range list {
		if v == cur {
			return list[(i+step+len(list))%len(list)]
		}
	}
	return list[0]
}

func (p *networkPage) updateForm(msg tea.KeyPressMsg) (Page, tea.Cmd) {
	key := msg.String()
	switch key {
	case "esc":
		p.mode, p.err = netOverview, nil
		return p, nil
	case "tab", "down":
		return p, p.moveForm(1)
	case "shift+tab", "up":
		return p, p.moveForm(-1)
	case "enter":
		if p.fFocus != nfApply {
			return p, p.moveForm(1)
		}
		f := p.formValue()
		if err := system.CheckIface(f); err != nil {
			p.err = err
			return p, nil
		}
		p.ifaces[p.edit] = f
		h := p.h
		return p, p.run("Applying the settings of "+f.Device+"...", func() error { return system.ApplyIface(h, f) })
	}
	switch p.fFocus {
	case nfEnabled:
		if key == "space" || key == "left" || key == "right" {
			p.form.Enabled = !p.form.Enabled
		}
	case nfMethod:
		if key == "space" || key == "left" || key == "right" {
			p.form.DHCP = !p.form.DHCP
		}
	case nfSpeed:
		switch key {
		case "space", "right":
			p.form.Speed = cycle(system.Speeds, p.form.Speed, 1)
		case "left":
			p.form.Speed = cycle(system.Speeds, p.form.Speed, -1)
		}
	case nfApply:
	default:
		var cmd tea.Cmd
		p.fInputs[p.fFocus], cmd = p.fInputs[p.fFocus].Update(msg)
		p.err = nil
		return p, cmd
	}
	return p, nil
}

func speedLabel(s string) string {
	if s == "" || s == "auto" {
		return "auto-negotiation"
	}
	n := map[string]string{"100": "100 Mbit", "1000": "1 Gbit", "10000": "10 Gbit"}[s]
	if n == "" {
		n = s + " Mbit"
	}
	return n + " full duplex"
}

// ipConfig is the right column: the configuration with what the device got,
// and the gateway check ("(ok)", "(no answer)" or "").
func (p *networkPage) ipConfig(i system.Iface) (text, check string) {
	if !i.Enabled {
		return "off", ""
	}
	st, known := p.status[i.Device]
	if i.DHCP {
		text = "dhcp"
		switch {
		case len(st.Addresses) > 0:
			text += " " + strings.Join(st.Addresses, ", ")
			if st.Gateway != "" {
				text += " via " + st.Gateway
			}
		case known:
			text += " (no address)"
		}
	} else {
		text = "static " + i.Address
		if i.Gateway != "" {
			text += " via " + i.Gateway
		}
	}
	if i.Speed != "" && i.Speed != "auto" {
		text += ", " + speedLabel(i.Speed)
	}
	switch {
	case st.Gateway == "":
	case st.GatewayOK:
		check = "(ok)"
	default:
		check = "(no answer)"
	}
	return text, check
}

func (p *networkPage) deviceLabel(i int) string {
	state := p.devices[i].State
	if st, ok := p.status[p.devices[i].Name]; ok && st.State != "" {
		state = st.State
	}
	return fmt.Sprintf("%s (%s)", p.devices[i].Name, state)
}

func (p *networkPage) View(width, height int) string {
	if p.mode == netForm {
		return p.viewForm(width)
	}
	out := []string{theme.Title.Render("Network devices"), ""}
	switch {
	case p.loadErr != nil:
		out = append(out, theme.Danger.Render(theme.Truncate("Could not list the network devices: "+p.loadErr.Error(), width)))
	case len(p.devices) == 0:
		out = append(out, theme.Notice.Render("No ethernet device found."))
	default:
		wLeft := 0
		for i := range p.devices {
			wLeft = max(wLeft, len(p.deviceLabel(i)))
		}
		wLeft = min(wLeft, width/3)
		for i := range p.devices {
			text, check := p.ipConfig(p.ifaces[i])
			right := theme.Truncate(text, width-wLeft-6-len(check))
			if check != "" {
				right += " " + check
			}
			row := theme.Pad(theme.Pad(theme.Truncate(p.deviceLabel(i), wLeft), wLeft)+"  "+right, width-2)
			switch {
			case p.focus == i && p.busy == "":
				out = append(out, theme.Selected.Render("> "+row))
			case check == "(no answer)":
				out = append(out, "  "+theme.Notice.Render(row))
			default:
				out = append(out, "  "+row)
			}
		}
	}
	out = append(out, "", button("Continue", p.focus == p.continueItem() && p.busy == ""), "")
	switch {
	case p.busy != "":
		out = append(out, theme.Dim.Render(p.busy))
	case p.err != nil:
		out = append(out, errorLine(p.err, width))
	default:
		out = append(out, theme.Dim.Render("Enter on a device changes its settings. IPv6 stays disabled."))
	}
	return strings.Join(out, "\n")
}

func (p *networkPage) viewForm(width int) string {
	d := p.devices[p.edit]
	out := []string{theme.Title.Render(fmt.Sprintf("Network device %s", d.Name)), theme.Dim.Render(d.MAC + "  " + p.deviceLabel(p.edit)), ""}
	toggle := func(i int, label, value string) string {
		marker, l := "  ", theme.Pad(label, 12)
		if p.fFocus == i {
			marker, l = "> ", theme.Title.Render(l)
		}
		return marker + l + " < " + value + " >"
	}
	onOff := map[bool]string{true: "on", false: "off"}
	method := map[bool]string{true: "DHCP", false: "static"}
	out = append(out, toggle(nfEnabled, "Enabled", onOff[p.form.Enabled]))
	if p.fieldShown(nfMethod) {
		out = append(out, toggle(nfMethod, "IPv4", method[p.form.DHCP]))
	}
	for _, i := range []int{nfAddress, nfGateway, nfDNS} {
		if p.fieldShown(i) {
			label := map[int]string{nfAddress: "Address", nfGateway: "Gateway", nfDNS: "DNS servers"}[i]
			out = append(out, field(label, 12, p.fInputs[i], p.fFocus == i, width))
		}
	}
	if p.fieldShown(nfSpeed) {
		out = append(out, toggle(nfSpeed, "Speed", speedLabel(p.form.Speed)))
	}
	out = append(out, "", button("Apply", p.fFocus == nfApply && p.busy == ""), "")
	switch {
	case p.busy != "":
		out = append(out, theme.Dim.Render(p.busy))
	case p.err != nil:
		out = append(out, errorLine(p.err, width))
	}
	return strings.Join(out, "\n")
}

func (p *networkPage) Help() string {
	switch {
	case p.busy != "":
		return ""
	case p.mode == netForm:
		return "↑/↓ field   ←/→ change   Enter next / apply   Esc cancel"
	}
	return "↑/↓ move   Enter change device / continue   r refresh   Esc back"
}

func (p *networkPage) Summary() []Line {
	var lines []Line
	for i, d := range p.devices {
		text, check := p.ipConfig(p.ifaces[i])
		if check != "" {
			text += " " + check
		}
		lines = append(lines, Line{d.Name, text})
	}
	if len(lines) == 0 {
		lines = []Line{{"Network", "no ethernet device"}}
	}
	return lines
}
