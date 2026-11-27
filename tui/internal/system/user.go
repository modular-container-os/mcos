package system

import (
	"fmt"
	"regexp"
	"strings"
)

var userRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// UserExists tells whether a user of that name exists.
func UserExists(h Host, name string) bool {
	_, err := h.Query("getent", "passwd", name)
	return err == nil
}

// CheckUserName tells what is wrong with a new administrator's name. ours
// is a user this program already created (going back and forth in the
// first boot must not fail on it).
func CheckUserName(h Host, name, ours string) error {
	switch {
	case name == "":
		return fmt.Errorf("enter a user name")
	case name == "root":
		return fmt.Errorf("please choose a name other than root")
	case !userRe.MatchString(name):
		return fmt.Errorf("user name: lowercase letters, digits, '_' and '-'")
	case name != ours && UserExists(h, name):
		return fmt.Errorf("user %q already exists", name)
	}
	return nil
}

var keyTypes = []string{"ssh-ed25519", "ssh-rsa", "ecdsa-sha2-", "sk-ssh-ed25519@openssh.com", "sk-ecdsa-sha2-"}

// CheckSSHKey tells what is wrong with a public key line ("" is fine: no key).
func CheckSSHKey(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	f := strings.Fields(key)
	if len(f) < 2 {
		return fmt.Errorf("SSH key: \"<type> <key> [comment]\", e.g. ssh-ed25519 AAAA...")
	}
	for _, t := range keyTypes {
		if strings.HasPrefix(f[0], t) {
			return nil
		}
	}
	return fmt.Errorf("SSH key: unknown key type %q", f[0])
}

// Admin is the administrator user of the first boot.
type Admin struct {
	Name     string
	Password string
	SSHKey   string // public key line, optional
}

// CreateAdmin creates (or, if it exists, updates) the administrator: member
// of wheel (passwordless sudo), password, authorized SSH key. Only then root
// is locked, so a failure leaves no system without a way to log in.
func CreateAdmin(h Host, a Admin) error {
	if a.Password == "" {
		return fmt.Errorf("the password must not be empty")
	}
	if err := CheckSSHKey(a.SSHKey); err != nil {
		return err
	}
	if !UserExists(h, a.Name) {
		if err := h.Mkdir("/home", 0o755, ""); err != nil {
			return err
		}
		if err := h.Exec("", "useradd", "--create-home", "--user-group", "--groups", "wheel", "--shell", "/bin/bash", a.Name); err != nil {
			return err
		}
	}
	if err := h.Exec(a.Name+":"+a.Password+"\n", "chpasswd"); err != nil {
		return err
	}
	if key := strings.TrimSpace(a.SSHKey); key != "" {
		dir := "/home/" + a.Name + "/.ssh"
		if err := h.Mkdir(dir, 0o700, a.Name); err != nil {
			return err
		}
		if err := h.WriteFile(dir+"/authorized_keys", []byte(key+"\n"), 0o600, a.Name); err != nil {
			return err
		}
	}
	return h.Exec("", "usermod", "--password", "!*", "root")
}
