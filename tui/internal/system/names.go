package system

import (
	"strings"
)

// Name describes an entry of a list (keymap, locale, time zone).
type Name struct {
	Label    string // shown next to the entry
	Keywords string // also searched, e.g. the English name of a language
}

// Files with the descriptions. KeymapNamesFile and LocaleNamesFile are made
// by mkosi.build.chroot (from xkeyboard-config's base.lst and the compiled
// locales); the time zones are described by tzdata's own tables.
const (
	KeymapNamesFile = "/usr/share/mcos/keymaps.tsv"
	LocaleNamesFile = "/usr/share/mcos/locales.tsv"
	ZoneTab         = "/usr/share/zoneinfo/zone.tab"
	ISO3166Tab      = "/usr/share/zoneinfo/iso3166.tab"
	TzdataZi        = "/usr/share/zoneinfo/tzdata.zi"
)

// readTSV reads "value<TAB>label[<TAB>keywords]" lines.
func readTSV(h Host, path string) map[string]Name {
	m := map[string]Name{}
	data, err := h.ReadFile(path)
	if err != nil {
		return m
	}
	for _, l := range strings.Split(string(data), "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 2 || f[0] == "" || strings.HasPrefix(f[0], "#") {
			continue
		}
		n := Name{Label: f[1]}
		if len(f) > 2 {
			n.Keywords = f[2]
		}
		m[f[0]] = n
	}
	return m
}

// KeymapNames describes the keymaps made from XKB layouts ("de-nodeadkeys":
// "German (no dead keys)"). The other, older console keymaps have no
// description anywhere.
func KeymapNames(h Host) map[string]Name { return readTSV(h, KeymapNamesFile) }

// LocaleNames names the compiled locales in their own language, with the
// English name as keywords ("de_DE.UTF-8": "Deutsch (Deutschland)", "German
// Germany").
func LocaleNames(h Host) map[string]Name { return readTSV(h, LocaleNamesFile) }

// TimezoneNames describes the time zones by country (zone.tab, iso3166.tab),
// with the region where a country has several ("Australia/Brisbane":
// "Australia, Queensland (most areas)"). Links (tzdata.zi) get the
// description of their target; Etc/ zones are fixed offsets.
func TimezoneNames(h Host) map[string]Name {
	countries := map[string]string{}
	if data, err := h.ReadFile(ISO3166Tab); err == nil {
		for _, l := range strings.Split(string(data), "\n") {
			if f := strings.SplitN(l, "\t", 2); len(f) == 2 && !strings.HasPrefix(l, "#") {
				countries[f[0]] = strings.TrimSpace(f[1])
			}
		}
	}
	m := map[string]Name{}
	if data, err := h.ReadFile(ZoneTab); err == nil {
		for _, l := range strings.Split(string(data), "\n") {
			f := strings.Split(l, "\t")
			if len(f) < 3 || strings.HasPrefix(l, "#") {
				continue
			}
			label := countries[f[0]]
			if label == "" {
				label = f[0]
			}
			if len(f) > 3 && f[3] != "" {
				label += ", " + f[3]
			}
			m[f[2]] = Name{Label: label, Keywords: f[0]}
		}
	}
	if data, err := h.ReadFile(TzdataZi); err == nil {
		for _, l := range strings.Split(string(data), "\n") {
			// "L <target> <link>"
			f := strings.Fields(l)
			if len(f) != 3 || f[0] != "L" {
				continue
			}
			if _, ok := m[f[2]]; ok {
				continue
			}
			label := "same as " + f[1]
			if t, ok := m[f[1]]; ok {
				label = t.Label + " (same as " + f[1] + ")"
			}
			m[f[2]] = Name{Label: label}
		}
	}
	return m
}

// TimezoneLabel is the description of a zone without an entry in
// TimezoneNames.
func TimezoneLabel(tz string) string {
	if strings.HasPrefix(tz, "Etc/") || tz == "UTC" {
		return "fixed offset from UTC"
	}
	return ""
}
