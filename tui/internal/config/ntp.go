package config

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"mcos/tui/internal/system"
	"mcos/tui/internal/theme"
)

// ntpCheck checks a server (replaced in tests).
var ntpCheck = func(server string) error { return system.CheckNTPServer(server, 3*time.Second) }

// ntpPage sets the NTP server of systemd-timesyncd and checks it.
type ntpPage struct {
	h       system.Host
	server  textinput.Model
	busy    bool
	failed  bool // the check failed: offer "try again" / "continue"
	focus   int  // 0 try again, 1 continue without a check
	err     error
	applied string
	checked bool
}

type ntpResult struct {
	server string
	check  error
}

// NewNTPPage asks for the NTP server.
func NewNTPPage() Page { return &ntpPage{} }

func (p *ntpPage) Title() string { return "Time server" }

func (p *ntpPage) Load(h system.Host) {
	p.h = h
	p.server = newInput(system.DefaultNTPServer, 253)
	p.server.SetValue(system.DefaultNTPServer)
	p.server.Focus()
}

func (p *ntpPage) Update(msg tea.Msg) (Page, tea.Cmd) {
	switch msg := msg.(type) {
	case appliedMsg:
		p.busy = false
		if msg.err != nil {
			p.err = msg.err
			return p, nil
		}
		r := msg.data.(ntpResult)
		p.applied = r.server
		if r.check == nil {
			p.checked = true
			return p, done
		}
		p.failed, p.focus, p.err = true, 0, r.check
		return p, nil
	case tea.KeyPressMsg:
		if p.busy {
			return p, nil
		}
		if p.failed {
			switch msg.String() {
			case "left", "right", "tab", "shift+tab":
				p.focus = 1 - p.focus
			case "esc":
				p.failed, p.err = false, nil
			case "enter", "space":
				if p.focus == 1 {
					return p, done
				}
				p.failed, p.err = false, nil
				return p, p.server.Focus()
			}
			return p, nil
		}
		switch msg.String() {
		case "esc":
			return p, back
		case "enter":
			server := strings.TrimSpace(p.server.Value())
			if server == "" {
				server = system.DefaultNTPServer
				p.server.SetValue(server)
			}
			p.busy, p.err = true, nil
			h := p.h
			return p, applyCmd(func() (any, error) {
				if err := system.SetNTPServer(h, server); err != nil {
					return nil, err
				}
				return ntpResult{server, ntpCheck(server)}, nil
			})
		}
	}
	var cmd tea.Cmd
	p.server, cmd = p.server.Update(msg)
	return p, cmd
}

func (p *ntpPage) View(width, height int) string {
	out := []string{
		theme.Title.Render("NTP server"),
		"",
		field("Server", 8, p.server, !p.failed, width),
		"",
	}
	switch {
	case p.busy:
		out = append(out, theme.Dim.Render("Checking the server..."))
	case p.failed:
		out = append(out, theme.Notice.Render("The server could not be validated."), errorLine(p.err, width), "",
			theme.Buttons([]string{"Try again", "Continue without a check"}, p.focus))
	case p.err != nil:
		out = append(out, errorLine(p.err, width))
	}
	return strings.Join(out, "\n")
}

func (p *ntpPage) Help() string {
	if p.failed {
		return "←/→ choose   Enter confirm"
	}
	return "Enter apply and check   Esc back"
}

func (p *ntpPage) Summary() []Line {
	v := p.applied
	switch {
	case v == "":
		v = "not configured"
	case !p.checked:
		v += " (not validated)"
	}
	return []Line{{"NTP server", v}}
}
