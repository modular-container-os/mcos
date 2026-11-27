package system

import (
	"fmt"
	"regexp"
	"strings"
)

// The files are written directly, as the bash first boot did, rather than
// through localed/timedated: that works the same with and without D-Bus.
const (
	VConsoleConf     = "/etc/vconsole.conf"
	LocaleConf       = "/etc/locale.conf"
	Localtime        = "/etc/localtime"
	NTPConf          = "/etc/systemd/timesyncd.conf.d/ntp.conf"
	FirstbootStarted = "/var/lib/mcos/firstboot.started"
	FirstbootDone    = "/var/lib/mcos/firstboot.done"
)

// lines splits command output into its non-empty lines.
func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// Keymaps are the console keymaps (localectl list-keymaps).
func Keymaps(h Host) ([]string, error) {
	out, err := h.Query("localectl", "list-keymaps")
	return lines(out), err
}

// SetKeymap writes KEYMAP= and loads it on the console right away.
func SetKeymap(h Host, keymap string) error {
	if err := h.WriteFile(VConsoleConf, []byte("KEYMAP="+keymap+"\n"), 0o644, ""); err != nil {
		return err
	}
	return h.Exec("", "systemctl", "restart", "systemd-vconsole-setup.service")
}

// Locales are the compiled locales (localectl list-locales).
func Locales(h Host) ([]string, error) {
	out, err := h.Query("localectl", "list-locales")
	return lines(out), err
}

// SetLocale writes LANG= and hands it to the services started from now on
// (the login prompts), as systemd-localed would.
func SetLocale(h Host, lang string) error {
	if err := h.WriteFile(LocaleConf, []byte("LANG="+lang+"\n"), 0o644, ""); err != nil {
		return err
	}
	return h.Exec("", "systemctl", "set-environment", "LANG="+lang)
}

// Timezones are the known time zones (timedatectl list-timezones).
func Timezones(h Host) ([]string, error) {
	out, err := h.Query("timedatectl", "list-timezones")
	return lines(out), err
}

var timezoneRe = regexp.MustCompile(`^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+)*$`)

// SetTimezone links /etc/localtime to the zone.
func SetTimezone(h Host, tz string) error {
	if !timezoneRe.MatchString(tz) || strings.Contains(tz, "..") {
		return fmt.Errorf("invalid time zone %q", tz)
	}
	return h.Symlink("../usr/share/zoneinfo/"+tz, Localtime)
}

// Hostname is the current host name.
func Hostname(h Host) string {
	out, err := h.Query("hostnamectl", "hostname")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

var hostnameRe = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)

// CheckHostname tells what is wrong with a host name, if anything.
func CheckHostname(name string) error {
	switch {
	case name == "":
		return fmt.Errorf("the host name must not be empty")
	case len(name) > 253 || !hostnameRe.MatchString(name):
		return fmt.Errorf("host name: letters, digits and '-', labels separated by '.'")
	}
	return nil
}

// SetHostname sets the static host name.
func SetHostname(h Host, name string) error {
	if err := CheckHostname(name); err != nil {
		return err
	}
	return h.Exec("", "hostnamectl", "hostname", name)
}

// MarkFirstbootStarted writes the marker that makes mcos-firstboot.service
// run again on the next boot if this one doesn't get to the end.
func MarkFirstbootStarted(h Host) error {
	return h.WriteFile(FirstbootStarted, []byte("started\n"), 0o644, "")
}

// MarkFirstbootDone writes the marker that keeps mcos-firstboot.service
// from running again.
func MarkFirstbootDone(h Host) error {
	return h.WriteFile(FirstbootDone, []byte("done\n"), 0o644, "")
}
