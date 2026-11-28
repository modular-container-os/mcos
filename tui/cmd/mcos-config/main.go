// mcos-config sets up and changes the configuration of a Modular Container
// OS system.
//
//	mcos-config firstboot [--dry-run]
//
// firstboot runs the first boot setup (mcos-firstboot.service): keyboard,
// language, timezone, administrator user, network, NTP server. Each page
// applies its settings when it is confirmed; at the end it writes
// /var/lib/mcos/firstboot.done (firstboot.started when it starts, so an
// interrupted first boot runs again). --dry-run changes nothing and prints what it
// would have changed (it still reads the system, e.g. the keymaps).
//
// Exit codes: 0 done, 1 error, 2 usage.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"mcos/tui/internal/config"
	"mcos/tui/internal/system"
	"mcos/tui/internal/theme"
)

// Set at build time (-ldflags "-X main.version=...").
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func usage(w io.Writer) {
	fmt.Fprint(w, `Usage: mcos-config COMMAND [OPTION]...

Commands:
  firstboot [--dry-run]   first boot setup: keyboard, language, timezone,
                          administrator, network, NTP server
  version                 print the version
`)
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "firstboot":
		return firstboot(args[1:], stdout, stderr)
	case "version", "--version":
		fmt.Fprintln(stdout, "mcos-config", version)
		return 0
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "mcos-config: unknown command %q\n", args[0])
		usage(stderr)
		return 2
	}
}

func firstboot(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("firstboot", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dryRun := fs.Bool("dry-run", false, "change nothing, print what would be changed")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "mcos-config firstboot: unexpected argument %q\n", fs.Arg(0))
		return 2
	}

	var host system.Host = system.Real{}
	var dry *system.DryRun
	if *dryRun {
		dry = &system.DryRun{Canned: sampleNetwork}
		host = dry
	} else if os.Geteuid() != 0 {
		fmt.Fprintln(stderr, "mcos-config firstboot: must run as root (or use --dry-run)")
		return 1
	}

	osr := readOSRelease()
	osName := osr["NAME"]
	if osName == "" {
		osName = "Modular Container OS"
	}
	ver := version
	if ver == "dev" && osr["IMAGE_VERSION"] != "" {
		ver = osr["IMAGE_VERSION"]
	}

	in, out, err := openTerminal()
	if err != nil {
		fmt.Fprintf(stderr, "mcos-config: %v\n", err)
		return 1
	}
	defer in.Close()
	defer out.Close()

	if err := system.MarkFirstbootStarted(host); err != nil {
		fmt.Fprintf(stderr, "mcos-config: %v\n", err)
		return 1
	}
	w := config.NewWizard(host, theme.Header{Title: osName + " setup", Version: ver}, osName, config.FirstbootPages())
	if _, err := tea.NewProgram(w, tea.WithInput(in), tea.WithOutput(out)).Run(); err != nil {
		fmt.Fprintf(stderr, "mcos-config: %v\n", err)
		return 1
	}
	if w.Finished() {
		// A clean console for the login prompt: leaving the alt screen
		// would bring back what was there before (boot messages)
		fmt.Fprint(out, clearScreen)
	}
	if dry != nil {
		fmt.Fprintln(stdout, "Dry run, these changes were not made:")
		dry.WriteChanges(stdout)
	}
	if !w.Finished() {
		return 1
	}
	return 0
}

// clearScreen moves the cursor home and clears the screen and scrollback.
const clearScreen = "\x1b[H\x1b[2J\x1b[3J"

// sampleNetwork stands in for nmcli in a dry run on a machine without it.
var sampleNetwork = map[string]string{
	"nmcli -t -f DEVICE,TYPE,STATE device":        "eth0:ethernet:connected\neth1:ethernet:unavailable\nlo:loopback:connected (externally)\n",
	"nmcli -t -f GENERAL.HWADDR device show eth0": `GENERAL.HWADDR:52\:54\:00\:12\:34\:56` + "\n",
	"nmcli -t -f GENERAL.HWADDR device show eth1": `GENERAL.HWADDR:52\:54\:00\:ab\:cd\:ef` + "\n",
	"nmcli -t -f UUID,TYPE,NAME connection show":  "5f1c0e0a-0000-4000-8000-000000000001:802-3-ethernet:Wired connection 1\n",
	"nmcli -t device show eth0":                   "GENERAL.STATE:100 (connected)\n",
	"nmcli -t device show eth1":                   "GENERAL.STATE:20 (unavailable)\n",
	"ip -4 -o addr show dev eth0 scope global":    "2: eth0    inet 10.0.2.15/24 brd 10.0.2.255 scope global dynamic eth0\n",
	"ip -4 route show default dev eth0":           "default via 10.0.2.2 proto dhcp src 10.0.2.15 metric 100\n",
	"ip -4 -o addr show dev eth1 scope global":    "",
	"ip -4 route show default dev eth1":           "",
	"ip -6 -o addr show dev eth0":                 "2: eth0    inet6 fec0::5054:ff:fe12:3456/64 scope site dynamic mngtmpaddr \\       valid_lft 86393sec preferred_lft 14393sec\n2: eth0    inet6 fe80::5054:ff:fe12:3456/64 scope link \\       valid_lft forever preferred_lft forever\n",
	"ip -6 route show default dev eth0":           "default via fe80::2 proto ra metric 100 expires 1798sec pref medium\n",
	"ip -6 -o addr show dev eth1":                 "",
	"ip -6 route show default dev eth1":           "",
	"ping -c 1 -W 2 -I eth0 10.0.2.2":             "1 received\n",
	"ping -c 1 -W 2 -I eth0 fe80::2":              "1 received\n",
}

// openTerminal opens /dev/tty, or stdin and stderr if there is no
// controlling terminal but they are one.
func openTerminal() (*os.File, *os.File, error) {
	in, out, err := tea.OpenTTY()
	if err == nil {
		return in, out, nil
	}
	if term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stderr.Fd()) {
		return os.Stdin, os.Stderr, nil
	}
	return nil, nil, fmt.Errorf("no terminal: %w", err)
}

// readOSRelease reads KEY=value pairs of os-release.
func readOSRelease() map[string]string {
	m := map[string]string{}
	for _, p := range []string{"/etc/os-release", "/usr/lib/os-release"} {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
			if !ok || strings.HasPrefix(k, "#") {
				continue
			}
			m[k] = strings.Trim(v, `"'`)
		}
		f.Close()
		return m
	}
	return m
}
