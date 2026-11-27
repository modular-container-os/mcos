package config

import (
	"errors"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"mcos/tui/internal/system"
	"mcos/tui/internal/theme"
)

const (
	fUser = iota
	fPassword
	fPassword2
	fCreate // the button
	userFocus
)

var userLabels = [fCreate]string{"User name", "Password", "Password (again)"}

// userPage creates the administrator: wheel member (passwordless sudo) with
// a password; root is locked afterwards.
type userPage struct {
	h       system.Host
	inputs  [fCreate]textinput.Model
	focus   int
	created string // the user this page created (may be applied again)
	busy    bool
	err     error
}

// NewUserPage asks for the administrator user.
func NewUserPage() Page { return &userPage{} }

func (p *userPage) Title() string { return "Administrator" }

func (p *userPage) Load(h system.Host) {
	p.h = h
	p.inputs[fUser] = newInput("e.g. admin", 32)
	p.inputs[fPassword] = newInput("", 256)
	p.inputs[fPassword2] = newInput("", 256)
	for _, i := range []int{fPassword, fPassword2} {
		p.inputs[i].EchoMode = textinput.EchoPassword
	}
	p.setFocus(fUser)
}

func (p *userPage) setFocus(i int) tea.Cmd {
	p.focus = i
	var cmd tea.Cmd
	for j := range p.inputs {
		if j == i {
			cmd = p.inputs[j].Focus()
		} else {
			p.inputs[j].Blur()
		}
	}
	return cmd
}

// check validates the form; it returns the field to fix.
func (p *userPage) check() (int, error) {
	name := strings.TrimSpace(p.inputs[fUser].Value())
	if err := system.CheckUserName(p.h, name, p.created); err != nil {
		return fUser, err
	}
	pw := p.inputs[fPassword].Value()
	switch {
	case pw == "":
		return fPassword, errors.New("the password must not be empty")
	case pw != p.inputs[fPassword2].Value():
		return fPassword2, errors.New("the passwords do not match")
	}
	return -1, nil
}

func (p *userPage) Update(msg tea.Msg) (Page, tea.Cmd) {
	switch msg := msg.(type) {
	case appliedMsg:
		p.busy, p.err = false, msg.err
		if msg.err == nil {
			p.created = msg.data.(string)
			// The password stays in memory only as long as needed
			p.inputs[fPassword].SetValue("")
			p.inputs[fPassword2].SetValue("")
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
		case "tab", "down":
			return p, p.setFocus((p.focus + 1) % userFocus)
		case "shift+tab", "up":
			return p, p.setFocus((p.focus + userFocus - 1) % userFocus)
		case "enter":
			if p.focus < fCreate {
				return p, p.setFocus(p.focus + 1)
			}
			if f, err := p.check(); err != nil {
				p.err = err
				return p, p.setFocus(f)
			}
			p.busy, p.err = true, nil
			a := system.Admin{
				Name:     strings.TrimSpace(p.inputs[fUser].Value()),
				Password: p.inputs[fPassword].Value(),
			}
			h := p.h
			return p, applyCmd(func() (any, error) { return a.Name, system.CreateAdmin(h, a) })
		}
		if p.focus == fCreate {
			return p, nil
		}
		var cmd tea.Cmd
		p.inputs[p.focus], cmd = p.inputs[p.focus].Update(msg)
		p.err = nil
		return p, cmd
	default:
		if p.focus == fCreate {
			return p, nil
		}
		// cursor blinking
		var cmd tea.Cmd
		p.inputs[p.focus], cmd = p.inputs[p.focus].Update(msg)
		return p, cmd
	}
}

func (p *userPage) View(width, height int) string {
	out := []string{
		theme.Title.Render("Administrator user"),
		"root logins are disabled; this user administers the system with sudo.",
		"",
	}
	for i := range p.inputs {
		out = append(out, field(userLabels[i], 17, p.inputs[i], i == p.focus, width))
	}
	out = append(out, "", button("Create and continue", p.focus == fCreate), "")
	switch {
	case p.busy:
		out = append(out, theme.Dim.Render("Creating the user..."))
	case p.err != nil:
		out = append(out, errorLine(p.err, width))
	}
	return strings.Join(out, "\n")
}

func (p *userPage) Help() string {
	return "Tab/↑/↓ move   Enter next / create user   Esc back"
}

func (p *userPage) Summary() []Line {
	v := p.created
	if v == "" {
		v = "not created"
	} else {
		v += " (use sudo for administration)"
	}
	return []Line{{"Administrator", v}}
}
