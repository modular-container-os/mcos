package system

import (
	"fmt"
	"os"
	"sync"
)

// Fake is a Host for tests: queries get the output of Outputs (keyed by
// CommandLine; a missing key is a failing command), and everything else
// is recorded in Log. Fail makes the change with that command line fail.
type Fake struct {
	Outputs map[string]string
	Fail    map[string]error

	mu  sync.Mutex
	Log []string
	// Files written (path -> content), and stdin of commands
	Files map[string]string
	Stdin map[string]string
}

func (f *Fake) Query(name string, args ...string) (string, error) {
	line := CommandLine(name, args...)
	f.mu.Lock()
	defer f.mu.Unlock()
	if out, ok := f.Outputs[line]; ok {
		return out, nil
	}
	return "", fmt.Errorf("%s: not found", line)
}

// ReadFile returns Files[path] (set them up before the test).
func (f *Fake) ReadFile(path string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.Files[path]; ok {
		return []byte(s), nil
	}
	return nil, fmt.Errorf("%s: %w", path, os.ErrNotExist)
}

func (f *Fake) change(line string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Log = append(f.Log, line)
	if err := f.Fail[line]; err != nil {
		return err
	}
	return nil
}

func (f *Fake) Exec(stdin, name string, args ...string) error {
	line := CommandLine(name, args...)
	f.mu.Lock()
	if f.Stdin == nil {
		f.Stdin = map[string]string{}
	}
	if stdin != "" {
		f.Stdin[line] = stdin
	}
	f.mu.Unlock()
	return f.change(line)
}

func (f *Fake) WriteFile(path string, data []byte, perm os.FileMode, owner string) error {
	f.mu.Lock()
	if f.Files == nil {
		f.Files = map[string]string{}
	}
	f.Files[path] = string(data)
	f.mu.Unlock()
	return f.change(fmt.Sprintf("write %s %o%s", path, perm, ownerNote(owner)))
}

func (f *Fake) Mkdir(path string, perm os.FileMode, owner string) error {
	return f.change(fmt.Sprintf("mkdir %s %o%s", path, perm, ownerNote(owner)))
}

func (f *Fake) Symlink(target, path string) error {
	return f.change(fmt.Sprintf("ln -sf %s %s", target, path))
}

// Changes is a copy of Log.
func (f *Fake) Changes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Log...)
}
