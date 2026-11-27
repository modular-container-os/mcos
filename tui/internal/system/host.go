// Package system reads and changes the configuration of the running system
// for mcos-config. Every access goes through a Host, so the same code runs
// for real, as a dry run (changes are only listed) and in tests.
package system

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Host is what the configuration code may do on the system.
type Host interface {
	// Query runs a command that only reads, and returns its output.
	Query(name string, args ...string) (string, error)
	// ReadFile reads a file.
	ReadFile(path string) ([]byte, error)
	// Exec runs a command that changes the system, with stdin as input.
	Exec(stdin, name string, args ...string) error
	// WriteFile writes a file (creating its directory with mode 0755),
	// owned by owner ("" = root).
	WriteFile(path string, data []byte, perm os.FileMode, owner string) error
	// Mkdir creates a directory (and its parents) owned by owner.
	Mkdir(path string, perm os.FileMode, owner string) error
	// Symlink makes path a symlink to target, replacing what is there.
	Symlink(target, path string) error
}

// Real is the Host of the running system.
type Real struct{}

func (Real) Query(name string, args ...string) (string, error) {
	return run("", name, args...)
}

func (Real) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

func (Real) Exec(stdin, name string, args ...string) error {
	_, err := run(stdin, name, args...)
	return err
}

func run(stdin, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), fmt.Errorf("%s: %s", name, msg)
	}
	return out.String(), nil
}

func (Real) WriteFile(path string, data []byte, perm os.FileMode, owner string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := chown(tmp, owner); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, perm); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func (Real) Mkdir(path string, perm os.FileMode, owner string) error {
	if err := os.MkdirAll(path, perm); err != nil {
		return err
	}
	if err := os.Chmod(path, perm); err != nil {
		return err
	}
	return chown(path, owner)
}

func (Real) Symlink(target, path string) error {
	tmp := path + ".tmp"
	os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func chown(path, owner string) error {
	if owner == "" {
		return nil
	}
	u, err := user.Lookup(owner)
	if err != nil {
		return err
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	return os.Lchown(path, uid, gid)
}

// DryRun runs queries for real but only records changes. Queries with
// Canned output (keyed by CommandLine) get that instead, e.g. a sample
// network on a development machine without nmcli.
type DryRun struct {
	Canned map[string]string

	mu      sync.Mutex
	changes []string
}

func (d *DryRun) Query(name string, args ...string) (string, error) {
	if c, ok := d.Canned[CommandLine(name, args...)]; ok {
		return c, nil
	}
	return Real{}.Query(name, args...)
}

func (d *DryRun) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

func (d *DryRun) record(s string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.changes = append(d.changes, s)
}

func (d *DryRun) Exec(stdin, name string, args ...string) error {
	s := CommandLine(name, args...)
	if stdin != "" {
		s += "   (with input on stdin)"
	}
	d.record(s)
	return nil
}

func (d *DryRun) WriteFile(path string, data []byte, perm os.FileMode, owner string) error {
	d.record(fmt.Sprintf("write %s (%o%s): %q", path, perm, ownerNote(owner), data))
	return nil
}

func (d *DryRun) Mkdir(path string, perm os.FileMode, owner string) error {
	d.record(fmt.Sprintf("mkdir %s (%o%s)", path, perm, ownerNote(owner)))
	return nil
}

func (d *DryRun) Symlink(target, path string) error {
	d.record(fmt.Sprintf("ln -sf %s %s", target, path))
	return nil
}

func ownerNote(owner string) string {
	if owner == "" {
		return ""
	}
	return ", owner " + owner
}

// Changes lists what would have been changed.
func (d *DryRun) Changes() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.changes...)
}

// WriteChanges prints the changes, one per line.
func (d *DryRun) WriteChanges(w io.Writer) {
	for _, c := range d.Changes() {
		fmt.Fprintln(w, c)
	}
}

// CommandLine is the command as a shell would show it (for logs and keys of
// canned output).
func CommandLine(name string, args ...string) string {
	parts := []string{name}
	for _, a := range args {
		if a == "" || strings.ContainsAny(a, " \t'\"\\$*?") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}
