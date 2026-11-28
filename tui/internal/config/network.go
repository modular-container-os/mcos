package config

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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
	nfMethod  // IPv4
	nfAddress
	nfMask
	nfGateway
	nfDNS
	nfMethod6 // IPv6
	nfAddress6
	nfPrefix6
	nfGateway6
	nfDNS6
	nfSpeed
	nfApply  // the buttons: Apply on the left,
	nfCancel // Cancel on the right
	netFormFields
)

// isInput tells whether a form field is a text input.
func isInput(i int) bool {
	switch i {
	case nfAddress, nfGateway, nfDNS, nfAddress6, nfGateway6, nfDNS6:
		return true
	}
	return false
}

// isSelect tells whether a form field is a select field (a list opens on Enter).
func isSelect(i int) bool { return i == nfMask || i == nfPrefix6 }

// netLabels are the labels of the form fields.
var netLabels = map[int]string{
	nfEnabled: "Enabled", nfMethod: "IPv4", nfAddress: "Address", nfMask: "Mask",
	nfGateway: "Gateway", nfDNS: "DNS servers", nfMethod6: "IPv6", nfAddress6: "IPv6 address",
	nfPrefix6: "IPv6 prefix", nfGateway6: "IPv6 gateway", nfDNS6: "IPv6 DNS", nfSpeed: "Speed",
}

// netLabelWidth is the width of the label column of the form.
const netLabelWidth = 12

// masks4 are the IPv4 masks of the Mask list: /8 ... /32.
var masks4 = func() []Item {
	var items []Item
	for bits := 8; bits <= 32; bits++ {
		items = append(items, Item{Value: fmt.Sprintf("/%d", bits), Label: net.IP(net.CIDRMask(bits, 32)).String()})
	}
	return items
}()

// prefixes6 are the IPv6 prefix lengths of the IPv6 prefix list.
var prefixes6 = []Item{
	{"/32", "", ""}, {"/40", "", ""}, {"/48", "site", ""}, {"/52", "", ""},
	{"/56", "site", ""}, {"/60", "", ""}, {"/64", "subnet (SLAAC)", ""}, {"/80", "", ""},
	{"/96", "", ""}, {"/112", "", ""}, {"/120", "", ""}, {"/124", "", ""},
	{"/126", "", ""}, {"/127", "point-to-point link", ""}, {"/128", "single address", ""},
}

// ipv6Labels are the IPv6 methods as the form shows them.
var ipv6Labels = map[string]string{"off": "off", "auto": "auto (SLAAC)", "dhcp": "DHCPv6", "manual": "manual"}

// networkPage shows the ethernet devices with what they got (addresses,
// gateway check) and configures each: on/off, DHCP or static IPv4, IPv6
// (off, SLAAC, DHCPv6 or manual), DNS, speed/duplex (nmcli under the hood).
// When it is first shown, it gives all devices the default profile (IPv4
// DHCP, IPv6 off).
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

	// The status is read again every netPollInterval while the page is
	// shown. gen is the current chain of ticks (a new one on every Enter);
	// seq counts the applies and refreshes, so a poll started before one
	// doesn't overwrite its newer status.
	gen, seq int

	// form state
	edit    int // device index
	form    system.Iface
	fFocus  int
	fInputs [netFormFields]textinput.Model // the isInput fields
	mask4   int                            // IPv4 prefix length (Mask)
	prefix6 int                            // IPv6 prefix length
	// sel is the open list of a select field (selField), drawn over the form
	sel      *selectList
	selField int
}

// NewNetworkPage configures the ethernet devices.
func NewNetworkPage() Page { return &networkPage{} }

func (p *networkPage) Title() string {
	if p.mode == netForm {
		return "Configure network device"
	}
	return "Network"
}

func (p *networkPage) Load(h system.Host) {
	p.h = h
	p.devices, p.loadErr = system.EthernetDevices(h)
	p.ifaces = nil
	for _, d := range p.devices {
		p.ifaces = append(p.ifaces, system.DefaultIface(d.Name))
	}
	p.status = map[string]system.DevStatus{}
	placeholders := map[int]string{
		nfAddress: "192.168.1.10", nfGateway: "optional, e.g. 192.168.1.1", nfDNS: "optional, e.g. 192.168.1.1, 9.9.9.9",
		nfAddress6: "2001:db8::10", nfGateway6: "optional, e.g. fe80::1", nfDNS6: "optional, e.g. 2001:db8::53",
	}
	for i := range netFormFields {
		if isInput(i) {
			p.fInputs[i] = newInput(placeholders[i], 128)
		}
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
		st[i.Device] = system.DeviceStatus(h, i.Device, d, i.IPv6On())
	}
	return netRefresh{devs, st}, nil
}

// run applies f (if any) off the UI loop, then reads the status again.
func (p *networkPage) run(busy string, f func() error) tea.Cmd {
	p.busy, p.err = busy, nil
	p.seq++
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

// netPollInterval is how often the page reads the status again while it is
// shown, so changes (a late DHCP lease, a cable plugged in) show up.
const netPollInterval = 5 * time.Second

type netTick struct{ gen int }

type netPolled struct {
	gen, seq int
	r        netRefresh
	err      error
}

// tick schedules the next poll of the current chain.
func (p *networkPage) tick() tea.Cmd {
	gen := p.gen
	return tea.Tick(netPollInterval, func(time.Time) tea.Msg { return netTick{gen} })
}

// poll reads the status off the UI loop, without blocking the page.
func (p *networkPage) poll() tea.Cmd {
	h, ifaces, gen, seq := p.h, append([]system.Iface(nil), p.ifaces...), p.gen, p.seq
	return func() tea.Msg {
		r, err := refresh(h, ifaces, false)
		return netPolled{gen, seq, r, err}
	}
}

// Enter gives the devices their default profiles the first time, and
// starts polling the status (a new chain: ticks of an earlier visit end).
func (p *networkPage) Enter() tea.Cmd {
	if p.loadErr != nil || len(p.devices) == 0 {
		return nil
	}
	p.gen++
	if p.setUp {
		return p.tick()
	}
	h, ifaces := p.h, append([]system.Iface(nil), p.ifaces...)
	return tea.Batch(p.run("Setting up DHCP, waiting for addresses...", func() error {
		return system.ResetEthernet(h, ifaces)
	}), p.tick())
}

// take shows a status read.
func (p *networkPage) take(r netRefresh) {
	p.status = r.status
	for i := range p.devices {
		for _, d := range r.devices {
			if d.Name == p.devices[i].Name {
				p.devices[i].State = d.State
			}
		}
	}
}

func (p *networkPage) continueItem() int { return len(p.devices) }

// setFormFocus moves the focus to field i. Leaving an address field moves a
// typed prefix ("10.0.2.99/25") into its select field.
func (p *networkPage) setFormFocus(i int) tea.Cmd {
	if old := p.fFocus; old != i && (old == nfAddress || old == nfAddress6) {
		if err := p.takePrefix(old); err != nil {
			p.err = err
		}
	}
	p.fFocus = i
	var cmd tea.Cmd
	for j := range netFormFields {
		switch {
		case !isInput(j):
		case j == i:
			cmd = p.fInputs[j].Focus()
		default:
			p.fInputs[j].Blur()
		}
	}
	return cmd
}

// splitAddr splits "address/prefix" into the address and the prefix length
// (def if there is none or it doesn't parse: then all of s is the address).
func splitAddr(s string, def int) (string, int) {
	pfx, err := netip.ParsePrefix(s)
	if err != nil {
		return s, def
	}
	return pfx.Addr().String(), pfx.Bits()
}

// joinAddr is "address/bits", or "" without an address.
func joinAddr(addr string, bits int) string {
	if addr == "" {
		return ""
	}
	return fmt.Sprintf("%s/%d", addr, bits)
}

// selectFor is the select field of an address field.
func selectFor(addrField int) int {
	if addrField == nfAddress6 {
		return nfPrefix6
	}
	return nfMask
}

// takePrefix moves a prefix typed into an address field into its select
// field, if the list has it.
func (p *networkPage) takePrefix(addrField int) error {
	in := &p.fInputs[addrField]
	addr, bits, ok := strings.Cut(strings.TrimSpace(in.Value()), "/")
	if !ok {
		return nil
	}
	sel := selectFor(addrField)
	v := "/" + strings.TrimSpace(bits)
	for _, it := range p.selectItems(sel) {
		if it.Value == v {
			in.SetValue(strings.TrimSpace(addr))
			p.setSelect(sel, v)
			return nil
		}
	}
	return fmt.Errorf("prefix %s: choose one under %s", v, netLabels[sel])
}

// selectItems are the entries of a select field's list.
func (p *networkPage) selectItems(field int) []Item {
	if field == nfPrefix6 {
		return prefixes6
	}
	return masks4
}

// selectValue is the value of a select field ("/24").
func (p *networkPage) selectValue(field int) string {
	if field == nfPrefix6 {
		return fmt.Sprintf("/%d", p.prefix6)
	}
	return fmt.Sprintf("/%d", p.mask4)
}

// setSelect sets a select field to a value of its list.
func (p *networkPage) setSelect(field int, v string) {
	var bits int
	if _, err := fmt.Sscanf(v, "/%d", &bits); err != nil {
		return
	}
	if field == nfPrefix6 {
		p.prefix6 = bits
	} else {
		p.mask4 = bits
	}
}

// stepSelect moves a select field to the previous or next entry of its list.
func (p *networkPage) stepSelect(field, step int) {
	items := p.selectItems(field)
	cur := p.selectValue(field)
	for i, it := range items {
		if it.Value == cur {
			p.setSelect(field, items[max(min(i+step, len(items)-1), 0)].Value)
			return
		}
	}
	p.setSelect(field, items[0].Value)
}

// selectText is a select field's value as shown: "/24  255.255.255.0".
func (p *networkPage) selectText(field int) string {
	v := p.selectValue(field)
	for _, it := range p.selectItems(field) {
		if it.Value == v && it.Label != "" {
			return v + "  " + it.Label
		}
	}
	return v
}

func (p *networkPage) openForm(i int) tea.Cmd {
	p.mode, p.edit, p.form, p.err, p.sel = netForm, i, p.ifaces[i], nil, nil
	if p.form.IPv6 == "" {
		p.form.IPv6 = "off"
	}
	addr, mask := splitAddr(p.form.Address, 24)
	addr6, prefix := splitAddr(p.form.Address6, 64)
	p.mask4, p.prefix6 = mask, prefix
	for f, v := range map[int]string{
		nfAddress: addr, nfGateway: p.form.Gateway, nfDNS: p.form.DNS,
		nfAddress6: addr6, nfGateway6: p.form.Gateway6, nfDNS6: p.form.DNS6,
	} {
		p.fInputs[f].SetValue(v)
	}
	p.fFocus = nfEnabled
	return p.setFormFocus(nfEnabled)
}

// formValue is the interface as the form has it.
func (p *networkPage) formValue() (system.Iface, error) {
	for _, i := range []int{nfAddress, nfAddress6} {
		if p.fieldShown(i) {
			if err := p.takePrefix(i); err != nil {
				return system.Iface{}, err
			}
		}
	}
	val := func(i int) string { return strings.TrimSpace(p.fInputs[i].Value()) }
	f := p.form
	f.Address = joinAddr(val(nfAddress), p.mask4)
	f.Gateway = val(nfGateway)
	f.DNS = val(nfDNS)
	f.Address6 = joinAddr(val(nfAddress6), p.prefix6)
	f.Gateway6 = val(nfGateway6)
	f.DNS6 = val(nfDNS6)
	return f, nil
}

// fieldShown tells whether a form field applies (the static IPv4 ones only
// for static IPv4, the IPv6 ones by the IPv6 method, nothing but "enabled"
// for a disabled device).
func (p *networkPage) fieldShown(i int) bool {
	switch {
	case i == nfEnabled || i == nfApply || i == nfCancel:
		return true
	case !p.form.Enabled:
		return false
	case i == nfAddress || i == nfMask || i == nfGateway:
		return !p.form.DHCP
	case i == nfAddress6 || i == nfPrefix6 || i == nfGateway6:
		return p.form.IPv6 == "manual"
	case i == nfDNS6:
		return p.form.IPv6On()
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
		p.setUp = true
		p.take(msg.data.(netRefresh))
		p.mode = netOverview
		return p, nil
	case netTick:
		switch {
		case msg.gen != p.gen:
			return p, nil // a chain of an earlier visit
		case p.busy != "":
			return p, p.tick() // the apply reads the status itself
		}
		return p, p.poll()
	case netPolled:
		if msg.gen != p.gen {
			return p, nil
		}
		// Not over the status of a newer apply or refresh; a failed read
		// keeps the last one
		if msg.seq == p.seq && p.busy == "" && msg.err == nil {
			p.take(msg.r)
		}
		return p, p.tick()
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
		if p.mode == netForm && isInput(p.fFocus) {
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
		return p, p.run("Reading the status...", nil)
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
	if p.sel != nil {
		// The list of a select field takes all keys
		if it, closed := p.sel.update(msg); closed {
			if it != nil {
				p.setSelect(p.selField, it.Value)
			}
			p.sel = nil
		}
		return p, nil
	}
	switch key {
	case "esc":
		p.mode, p.err = netOverview, nil
		return p, nil
	case "tab", "down":
		return p, p.moveForm(1)
	case "shift+tab", "up":
		return p, p.moveForm(-1)
	case "enter":
		switch p.fFocus {
		case nfCancel:
			p.mode, p.err = netOverview, nil
			return p, nil
		case nfApply:
		case nfMask, nfPrefix6:
			p.sel, p.selField, p.err = newSelectList(p.selectItems(p.fFocus), p.selectValue(p.fFocus)), p.fFocus, nil
			return p, nil
		default:
			return p, p.moveForm(1)
		}
		f, err := p.formValue()
		if err == nil {
			err = system.CheckIface(f)
		}
		if err != nil {
			p.err = err
			return p, nil
		}
		p.ifaces[p.edit] = f
		h := p.h
		return p, p.run("Applying "+f.Device+"...", func() error { return system.ApplyIface(h, f) })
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
	case nfMethod6:
		switch key {
		case "space", "right":
			p.form.IPv6 = cycle(system.IPv6Methods, p.form.IPv6, 1)
		case "left":
			p.form.IPv6 = cycle(system.IPv6Methods, p.form.IPv6, -1)
		}
	case nfMask, nfPrefix6:
		switch key {
		case "space", "right":
			p.stepSelect(p.fFocus, 1)
		case "left":
			p.stepSelect(p.fFocus, -1)
		}
	case nfSpeed:
		switch key {
		case "space", "right":
			p.form.Speed = cycle(system.Speeds, p.form.Speed, 1)
		case "left":
			p.form.Speed = cycle(system.Speeds, p.form.Speed, -1)
		}
	case nfApply, nfCancel:
		if key == "left" || key == "right" {
			return p, p.setFormFocus(nfApply + nfCancel - p.fFocus)
		}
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

// gatewayCheck is "(ok)", "(no answer)", or "" without a gateway.
func gatewayCheck(gw string, ok bool) string {
	switch {
	case gw == "":
		return ""
	case ok:
		return "(ok)"
	}
	return "(no answer)"
}

// ipConfig4 is the IPv4 line of the right column: the configuration with
// what the device got, and the gateway check.
func (p *networkPage) ipConfig4(i system.Iface) (text, check string) {
	if !i.Enabled {
		return "off", ""
	}
	st, known := p.status[i.Device]
	if i.DHCP {
		text = "IPv4 dhcp"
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
		text = "IPv4 static " + i.Address
		if i.Gateway != "" {
			text += " via " + i.Gateway
		}
	}
	if i.Speed != "" && i.Speed != "auto" {
		text += ", " + speedLabel(i.Speed)
	}
	return text, gatewayCheck(st.Gateway, st.GatewayOK)
}

// ipConfig6 is the IPv6 line of the right column (enabled devices).
func (p *networkPage) ipConfig6(i system.Iface) (text, check string) {
	st, known := p.status[i.Device]
	switch i.IPv6 {
	case "auto", "dhcp":
		text = "IPv6 " + i.IPv6
		switch {
		case len(st.Addresses6) > 0:
			text += " " + strings.Join(st.Addresses6, ", ")
			if st.Gateway6 != "" {
				text += " via " + st.Gateway6
			}
		case known:
			text += " (no address)"
		}
	case "manual":
		text = "IPv6 static " + i.Address6
		if i.Gateway6 != "" {
			text += " via " + i.Gateway6
		}
	default:
		return "IPv6 off", ""
	}
	return text, gatewayCheck(st.Gateway6, st.Gateway6OK)
}

// dropGateway removes " via <gateway>" from a line of the right column.
func dropGateway(text string) string {
	before, after, ok := strings.Cut(text, " via ")
	if !ok {
		return text
	}
	if i := strings.Index(after, ","); i >= 0 {
		return before + after[i:]
	}
	return before
}

// ipLines are the lines of the right column of a device: IPv4 and IPv6, or
// just "off".
func (p *networkPage) ipLines(i system.Iface) (texts, checks []string) {
	t, c := p.ipConfig4(i)
	texts, checks = []string{t}, []string{c}
	if i.Enabled {
		t, c = p.ipConfig6(i)
		texts, checks = append(texts, t), append(checks, c)
	}
	return texts, checks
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
		return p.viewForm(width, height)
	}
	var out []string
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
		// One row per address family: the device in the first, the
		// selection (reverse video) over both
		for i := range p.devices {
			texts, checks := p.ipLines(p.ifaces[i])
			for j, text := range texts {
				check := checks[j]
				room := width - wLeft - 4 // marker, device column, gap
				if check != "" {
					room -= len(check) + 1
				}
				// Too long: the gateway goes first (its check stays)
				if lipgloss.Width(text) > room {
					text = dropGateway(text)
				}
				right := theme.Truncate(text, room)
				if check != "" {
					right += " " + check
				}
				left := ""
				if j == 0 {
					left = theme.Truncate(p.deviceLabel(i), wLeft)
				}
				row := theme.Pad(theme.Pad(left, wLeft)+"  "+right, width-2)
				marker := "  "
				if j == 0 {
					marker = "> "
				}
				switch {
				case p.focus == i && p.busy == "":
					out = append(out, theme.Selected.Render(marker+row))
				case check == "(no answer)":
					out = append(out, "  "+theme.Notice.Render(row))
				default:
					out = append(out, "  "+row)
				}
			}
		}
	}
	if p.err != nil {
		out = append(out, "", errorLine(p.err, width))
	}
	return strings.Join(out, "\n")
}

// viewForm draws the device form, and the open list of a select field over
// it.
func (p *networkPage) viewForm(width, height int) string {
	d := p.devices[p.edit]
	out := []string{theme.Dim.Render(p.deviceLabel(p.edit) + "  " + d.MAC), ""}
	label := func(i int) string {
		marker, l := "  ", theme.Pad(netLabels[i], netLabelWidth)
		if p.fFocus == i {
			marker, l = "> ", theme.Title.Render(l)
		}
		return marker + l
	}
	onOff := map[bool]string{true: "on", false: "off"}
	method := map[bool]string{true: "DHCP", false: "static"}
	rowOf := map[int]int{}
	for i := range nfApply {
		if !p.fieldShown(i) {
			continue
		}
		rowOf[i] = len(out)
		switch {
		case isInput(i):
			out = append(out, field(netLabels[i], netLabelWidth, p.fInputs[i], p.fFocus == i, width))
		case isSelect(i):
			out = append(out, label(i)+" ["+p.selectText(i)+" ▼]")
		default:
			value := map[int]string{
				nfEnabled: onOff[p.form.Enabled], nfMethod: method[p.form.DHCP],
				nfMethod6: ipv6Labels[p.form.IPv6], nfSpeed: speedLabel(p.form.Speed),
			}[i]
			out = append(out, label(i)+" < "+value+" >")
		}
	}
	// Apply on the left end, Cancel on the right end of the row (Footer).
	// The blank line before an error only if it fits (the full form takes
	// the whole height of an 80x25 console).
	if p.err != nil {
		if len(out)+2 <= height {
			out = append(out, "")
		}
		out = append(out, errorLine(p.err, width))
	}
	form := strings.Join(out, "\n")
	if p.sel == nil {
		return form
	}
	// The list opens over the field's value, its current entry on the
	// field's line, moved up or down so that it stays below the device line
	// and within the form; it leaves the labels readable.
	const top = 2 // below the device line and the blank line
	rows := max(min(len(p.sel.items), len(out)-top-2, 10), 1)
	maxY := len(out) - rows - 2
	if !p.sel.placed {
		field := rowOf[p.selField]
		y := max(min(field-1-rows/2, maxY), top)
		p.sel.offset = max(min(p.sel.cursor-(field-1-y), len(p.sel.items)-rows), 0)
		p.sel.y, p.sel.placed = y, true
	}
	// The lines of the list are blank right of it (no stray pieces of the
	// values behind it)
	x, y, box := 2+netLabelWidth, max(min(p.sel.y, maxY), top), p.sel.view(rows)
	blank := strings.TrimSuffix(strings.Repeat(strings.Repeat(" ", max(lipgloss.Width(form)-x, 0))+"\n", lipgloss.Height(box)), "\n")
	return overlay(form, x, y, blank, box)
}

// Footer: the overview's Apply and continue, or the form's Apply at the
// left end and Cancel at the right end; the status in between.
func (p *networkPage) Footer(width int) string {
	if p.mode != netForm {
		return footer(width, button(applyLabel, p.focus == p.continueItem() && p.busy == ""), p.busy)
	}
	cancel := button("Cancel", p.fFocus == nfCancel && p.busy == "")
	left := footer(width-lipgloss.Width(cancel)-3, button("Apply", p.fFocus == nfApply && p.busy == ""), p.busy)
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(cancel), 3)
	return left + strings.Repeat(" ", gap) + cancel
}

func (p *networkPage) Help() string {
	switch {
	case p.busy != "":
		return ""
	case p.sel != nil:
		return "↑/↓ choose   Enter select   Esc close"
	case p.mode == netForm && isSelect(p.fFocus):
		return "↑/↓ field   ←/→ change   Enter list   Esc cancel"
	case p.mode == netForm:
		return "↑/↓ field   ←/→ change   Enter next / apply / cancel   Esc cancel"
	}
	return "↑/↓ move   Enter change device / apply and continue   r refresh   Esc back"
}

func (p *networkPage) Summary() []Line {
	var lines []Line
	for i, d := range p.devices {
		texts, checks := p.ipLines(p.ifaces[i])
		for j, text := range texts {
			if checks[j] != "" {
				text += " " + checks[j]
			}
			l := Line{Value: text}
			if j == 0 {
				l.Label = d.Name
			}
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		lines = []Line{{"Network", "no ethernet device"}}
	}
	return lines
}
