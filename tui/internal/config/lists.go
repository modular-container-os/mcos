package config

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"mcos/tui/internal/system"
	"mcos/tui/internal/theme"
)

// Curated lists (value, description): what the pages offer before a
// search. The search goes through all entries, described by the files of
// system.KeymapNames, LocaleNames and TimezoneNames. The languages must be
// among the ones mkosi.build.chroot compiles.
var (
	curatedKeymaps = []Item{
		{"us", "English (US)", ""},
		{"gb", "English (UK)", ""},
		{"de", "German", ""},
		{"de-nodeadkeys", "German, no dead keys", ""},
		{"ch", "Swiss German", ""},
		{"fr", "French", ""},
		{"es", "Spanish", ""},
		{"it", "Italian", ""},
		{"nl", "Dutch", ""},
		{"pt", "Portuguese", ""},
		{"pl", "Polish", ""},
		{"cz", "Czech", ""},
		{"se", "Swedish", ""},
		{"dk", "Danish", ""},
		{"no", "Norwegian", ""},
	}
	curatedLocales = []Item{
		{"en_US.UTF-8", "English (United States)", ""},
		{"en_GB.UTF-8", "English (United Kingdom)", ""},
		{"de_DE.UTF-8", "Deutsch (Deutschland)", ""},
		{"de_CH.UTF-8", "Deutsch (Schweiz)", ""},
		{"fr_FR.UTF-8", "Français (France)", ""},
		{"es_ES.UTF-8", "Español (España)", ""},
		{"it_IT.UTF-8", "Italiano (Italia)", ""},
		{"nl_NL.UTF-8", "Nederlands (Nederland)", ""},
		{"pt_PT.UTF-8", "Português (Portugal)", ""},
		{"pl_PL.UTF-8", "Polski (Polska)", ""},
		{"cs_CZ.UTF-8", "Čeština (Česko)", ""},
		{"sv_SE.UTF-8", "Svenska (Sverige)", ""},
		{"da_DK.UTF-8", "Dansk (Danmark)", ""},
		{"nb_NO.UTF-8", "Norsk bokmål (Norge)", ""},
	}
	curatedTimezones = []Item{
		{"UTC", "Coordinated Universal Time", ""},
		{"Europe/Berlin", "Germany", ""},
		{"Europe/Vienna", "Austria", ""},
		{"Europe/Zurich", "Switzerland", ""},
		{"Europe/London", "United Kingdom", ""},
		{"Europe/Dublin", "Ireland", ""},
		{"Europe/Paris", "France", ""},
		{"Europe/Brussels", "Belgium", ""},
		{"Europe/Amsterdam", "Netherlands", ""},
		{"Europe/Madrid", "Spain", ""},
		{"Europe/Rome", "Italy", ""},
		{"Europe/Lisbon", "Portugal", ""},
		{"Europe/Warsaw", "Poland", ""},
		{"Europe/Prague", "Czechia", ""},
		{"Europe/Stockholm", "Sweden", ""},
		{"Europe/Copenhagen", "Denmark", ""},
		{"Europe/Oslo", "Norway", ""},
		{"Europe/Helsinki", "Finland", ""},
		{"America/New_York", "US Eastern", ""},
		{"America/Chicago", "US Central", ""},
		{"America/Denver", "US Mountain", ""},
		{"America/Los_Angeles", "US Pacific", ""},
	}
)

// listPage is a page that picks one entry of a list and applies it.
type listPage struct {
	title, question, summaryLabel string
	def                           string
	curated                       []Item
	// all lists every entry (nil: only the curated ones)
	all   func(h system.Host) ([]string, error)
	apply func(h system.Host, value string) error
	// names describe the entries of all; fallback those without a name
	names    func(h system.Host) map[string]system.Name
	fallback func(value string) string
	// onlyAvailable: offer only the curated entries that all lists
	onlyAvailable bool

	h       system.Host
	picker  picker
	applied string
	busy    bool
	err     error
}

// NewKeyboardPage picks the console keymap; it applies right away, so the
// following pages are typed with it.
func NewKeyboardPage() Page {
	return &listPage{
		title: "Keyboard", question: "Keyboard layout", summaryLabel: "Keyboard",
		def: "us", curated: curatedKeymaps, all: system.Keymaps, apply: system.SetKeymap,
		names: system.KeymapNames, fallback: func(string) string { return "console keymap" },
	}
}

// NewLanguagePage picks the system language (LANG).
func NewLanguagePage() Page {
	return &listPage{
		title: "Language", question: "Language of the system", summaryLabel: "Language",
		def: "en_US.UTF-8", curated: curatedLocales, all: system.Locales, apply: system.SetLocale,
		names: system.LocaleNames, onlyAvailable: true,
		fallback: func(v string) string {
			if strings.HasPrefix(v, "C.") || v == "C" || v == "POSIX" {
				return "no language (English messages)"
			}
			return ""
		},
	}
}

// NewTimezonePage picks the time zone.
func NewTimezonePage() Page {
	return &listPage{
		title: "Timezone", question: "Time zone", summaryLabel: "Timezone",
		def: "UTC", curated: curatedTimezones, all: system.Timezones, apply: system.SetTimezone,
		names: system.TimezoneNames, fallback: system.TimezoneLabel,
	}
}

func (p *listPage) Title() string { return p.title }

func (p *listPage) Load(h system.Host) {
	p.h = h
	names := map[string]system.Name{}
	if p.names != nil {
		names = p.names(h)
	}
	// The curated label wins, then the description file, then the fallback
	describe := func(v string) Item {
		it := Item{Value: v, Label: names[v].Label, Keywords: names[v].Keywords}
		for _, c := range p.curated {
			if c.Value == v {
				it.Label = c.Label
				if n := names[v].Label; n != "" && n != c.Label {
					it.Keywords += " " + n
				}
			}
		}
		if it.Label == "" && p.fallback != nil {
			it.Label = p.fallback(v)
		}
		return it
	}
	var all []Item
	available := map[string]bool{}
	if p.all != nil {
		if values, err := p.all(h); err == nil {
			for _, v := range values {
				available[v] = true
				all = append(all, describe(v))
			}
		}
	}
	var curated []Item
	for _, it := range p.curated {
		if !p.onlyAvailable || len(available) == 0 || available[it.Value] {
			curated = append(curated, describe(it.Value))
		}
	}
	p.picker = newPicker(curated, all)
	p.picker.selectValue(p.def)
}

func (p *listPage) Update(msg tea.Msg) (Page, tea.Cmd) {
	switch msg := msg.(type) {
	case appliedMsg:
		p.busy, p.err = false, msg.err
		if msg.err == nil {
			p.applied = msg.data.(string)
			return p, done
		}
	case tea.KeyPressMsg:
		if p.busy {
			return p, nil
		}
		switch msg.String() {
		case "enter":
			it, ok := p.picker.selected()
			if !ok {
				return p, nil
			}
			p.busy, p.err = true, nil
			h, apply := p.h, p.apply
			return p, applyCmd(func() (any, error) { return it.Value, apply(h, it.Value) })
		case "esc":
			if p.picker.search.Value() != "" {
				p.picker.search.SetValue("")
				p.picker.cursor, p.picker.offset = 0, 0
				p.picker.selectValue(p.def)
				return p, nil
			}
			return p, back
		}
		return p, p.picker.update(msg)
	}
	return p, nil
}

func (p *listPage) View(width, height int) string {
	out := []string{theme.Title.Render(p.question), ""}
	out = append(out, p.picker.view(width, listRows(height)), "")
	// Always a status line, so the box keeps its size
	switch {
	case p.busy:
		out = append(out, theme.Dim.Render("Applying..."))
	case p.err != nil:
		out = append(out, errorLine(p.err, width))
	default:
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}

func (p *listPage) Help() string {
	return "↑/↓ choose   type to search   Enter apply and continue   Esc back"
}

func (p *listPage) Summary() []Line {
	v := p.applied
	if v == "" {
		v = "not set"
	}
	return []Line{{p.summaryLabel, v}}
}
