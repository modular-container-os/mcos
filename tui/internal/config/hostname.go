package config

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"mcos/tui/internal/system"
	"mcos/tui/internal/theme"
)

// hostnamePage sets the static host name.
type hostnamePage struct {
	h       system.Host
	input   textinput.Model
	onApply bool // focus on the button
	busy    bool
	err     error
	applied string
}

// NewHostnamePage asks for the host name.
func NewHostnamePage() Page { return &hostnamePage{} }

func (p *hostnamePage) Title() string { return "Host name" }

func (p *hostnamePage) Load(h system.Host) {
	p.h = h
	p.input = newInput("e.g. node1.example.com", 253)
	name := system.Hostname(h)
	if name == "" || name == "localhost" {
		name = "mcos"
	}
	p.input.SetValue(name)
	p.input.Focus()
}

func (p *hostnamePage) Update(msg tea.Msg) (Page, tea.Cmd) {
	switch msg := msg.(type) {
	case appliedMsg:
		p.busy, p.err = false, msg.err
		if msg.err == nil {
			p.applied = msg.data.(string)
			return p, done
		}
		return p, nil
	case tea.KeyPressMsg:
		if p.busy {
			return p, nil
		}
		switch msg.String() {
		case "esc":
			return p, back
		case "tab", "down", "shift+tab", "up":
			p.onApply = !p.onApply
			if p.onApply {
				p.input.Blur()
				return p, nil
			}
			return p, p.input.Focus()
		case "enter":
			if !p.onApply {
				p.onApply = true
				p.input.Blur()
				return p, nil
			}
			name := strings.TrimSpace(p.input.Value())
			if err := system.CheckHostname(name); err != nil {
				p.err, p.onApply = err, false
				return p, p.input.Focus()
			}
			p.busy, p.err = true, nil
			h := p.h
			return p, applyCmd(func() (any, error) { return name, system.SetHostname(h, name) })
		}
		if p.onApply {
			return p, nil
		}
		p.err = nil
	}
	if p.onApply {
		return p, nil
	}
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	return p, cmd
}

func (p *hostnamePage) View(width, height int) string {
	out := []string{
		theme.Title.Render("Host name"),
		"",
		field("Host name", 10, p.input, !p.onApply, width),
		"",
		button("Apply and continue", p.onApply),
		"",
	}
	switch {
	case p.busy:
		out = append(out, theme.Dim.Render("Applying..."))
	case p.err != nil:
		out = append(out, errorLine(p.err, width))
	}
	return strings.Join(out, "\n")
}

func (p *hostnamePage) Help() string { return "Tab/↑/↓ move   Enter next / apply   Esc back" }

func (p *hostnamePage) Summary() []Line {
	v := p.applied
	if v == "" {
		v = "not set"
	}
	return []Line{{"Host name", v}}
}
