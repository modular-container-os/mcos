// mcos-tui is the text UI of the Modular Container OS installer.
//
//	mcos-tui select-disk [--exclude DEV]... [--title TEXT] [--image-id ID] [--lsblk-json FILE]
//	mcos-tui progress --log FILE --status FILE --disk DEV [--title TEXT]
//
// The top bar shows the version mcos-tui was built for (the image version),
// or IMAGE_VERSION of os-release for a development build.
//
// select-disk asks for the disk to install on and confirms that it gets
// erased. It draws on /dev/tty, so its output can be captured:
//
//	exit 0  the chosen disk's device path is printed on stdout
//	exit 3  the user wants to leave the installer and reboot
//	other   error (the caller falls back to another dialog)
//
// progress shows the install that the installer script runs in the
// background, and doesn't run anything itself. It follows the log FILE (lines
// "@step TEXT" name the current step) until the status FILE holds the
// install's exit code. On success it counts down 10 seconds; on failure it
// asks what to do:
//
//	exit 0  installed, reboot now
//	exit 3  failed, the user wants to reboot
//	exit 4  failed, the user wants a shell
//	exit 5  failed, the user wants to try again (choose the disk again)
//	other   error (the caller shows the log as text instead)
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

	"mcos/tui/internal/disks"
	"mcos/tui/internal/theme"
	"mcos/tui/internal/ui"
)

// Set at build time (-ldflags "-X main.version=...").
var version = "dev"

const (
	exitOK     = 0
	exitError  = 1
	exitUsage  = 2
	exitReboot = 3
	exitShell  = 4
	exitRetry  = 5
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return exitUsage
	}
	switch args[0] {
	case "select-disk":
		return selectDisk(args[1:], stdout, stderr)
	case "progress":
		return progress(args[1:], stderr)
	case "--version", "version":
		fmt.Fprintln(stdout, "mcos-tui", version)
		return exitOK
	case "-h", "--help", "help":
		usage(stdout)
		return exitOK
	default:
		fmt.Fprintf(stderr, "mcos-tui: unknown command %q\n", args[0])
		usage(stderr)
		return exitUsage
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `Usage: mcos-tui COMMAND [OPTION]...

Commands:
  select-disk   ask for the disk to install on and confirm that it is erased;
                prints the disk on stdout (exit 0), exit 3: reboot wanted
  progress      show the install that runs in the background; exit 0: installed,
                reboot; after a failure 3: reboot, 4: shell, 5: try again
  version       print the version
`)
}

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func selectDisk(args []string, stdout, stderr io.Writer) int {
	osr := readOSRelease()
	osName := osr["NAME"]
	if osName == "" {
		osName = "Modular Container OS"
	}

	fs := flag.NewFlagSet("select-disk", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var exclude listFlag
	fs.Var(&exclude, "exclude", "device not to offer, e.g. the installer medium (repeatable)")
	title := fs.String("title", osName+" installer", "text of the top bar")
	imageID := fs.String("image-id", osr["IMAGE_ID"], "image ID of the partition labels of an installation (default: IMAGE_ID of os-release)")
	lsblkJSON := fs.String("lsblk-json", "", "read the disks from this lsblk JSON file instead of running lsblk (testing)")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "mcos-tui select-disk: unexpected argument %q\n", fs.Arg(0))
		return exitUsage
	}
	if *imageID == "" {
		*imageID = "MCOS"
	}

	list := func() ([]disks.Disk, error) {
		var all []disks.Disk
		var err error
		if *lsblkJSON != "" {
			var data []byte
			if data, err = os.ReadFile(*lsblkJSON); err == nil {
				all, err = disks.Parse(data, *imageID)
			}
		} else {
			all, err = disks.List(*imageID)
		}
		return disks.Candidates(all, exclude), err
	}

	m := ui.NewSelectDisk(theme.Header{Title: *title, Version: imageVersion(osr)}, osName, list)
	if err := runProgram(m); err != nil {
		fmt.Fprintf(stderr, "mcos-tui: %v\n", err)
		return exitError
	}
	action, disk := m.Result()
	switch action {
	case ui.Install:
		fmt.Fprintln(stdout, disk)
		return exitOK
	case ui.Reboot:
		return exitReboot
	default:
		return exitError
	}
}

func progress(args []string, stderr io.Writer) int {
	osr := readOSRelease()
	osName := osr["NAME"]
	if osName == "" {
		osName = "Modular Container OS"
	}

	fs := flag.NewFlagSet("progress", flag.ContinueOnError)
	fs.SetOutput(stderr)
	logPath := fs.String("log", "", "the log of the install (required)")
	statusPath := fs.String("status", "", "the file the install's exit code is written to at the end (required)")
	disk := fs.String("disk", "", "the disk being installed on (required)")
	title := fs.String("title", osName+" installer", "text of the top bar")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() > 0 || *logPath == "" || *statusPath == "" || *disk == "" {
		fmt.Fprintln(stderr, "mcos-tui progress: --log, --status and --disk are required")
		return exitUsage
	}

	m := ui.NewProgress(theme.Header{Title: *title, Version: imageVersion(osr)}, osName, *disk, *logPath, *statusPath)
	if err := runProgram(m); err != nil {
		fmt.Fprintf(stderr, "mcos-tui: %v\n", err)
		return exitError
	}
	action, _ := m.Result()
	switch action {
	case ui.RebootDone:
		return exitOK
	case ui.RebootChosen:
		return exitReboot
	case ui.ShellChosen:
		return exitShell
	case ui.RetryChosen:
		return exitRetry
	default:
		return exitError
	}
}

// runProgram runs m on the terminal.
func runProgram(m tea.Model) error {
	in, out, err := openTerminal()
	if err != nil {
		return err
	}
	defer in.Close()
	defer out.Close()
	_, err = tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out)).Run()
	return err
}

// imageVersion is the version for the top bar: the one mcos-tui was built for,
// or IMAGE_VERSION of os-release for a development build.
func imageVersion(osr map[string]string) string {
	if version == "dev" && osr["IMAGE_VERSION"] != "" {
		return osr["IMAGE_VERSION"]
	}
	return version
}

// openTerminal opens the terminal to draw on: /dev/tty, or, for a process
// without a controlling terminal, stdin and stderr if they are one.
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
