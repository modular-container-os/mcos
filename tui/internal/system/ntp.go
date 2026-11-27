package system

import (
	"fmt"
	"net"
	"time"
)

// DefaultNTPServer is offered when none is configured.
const DefaultNTPServer = "0.pool.ntp.org"

// SetNTPServer configures systemd-timesyncd to use server and (re)starts it.
func SetNTPServer(h Host, server string) error {
	if server == "" {
		return fmt.Errorf("enter an NTP server")
	}
	if err := h.WriteFile(NTPConf, []byte("[Time]\nNTP="+server+"\n"), 0o644, ""); err != nil {
		return err
	}
	if err := h.Exec("", "systemctl", "enable", "systemd-timesyncd.service"); err != nil {
		return err
	}
	return h.Exec("", "systemctl", "restart", "systemd-timesyncd.service")
}

// CheckNTPServer succeeds if server answers an SNTP request on UDP port 123
// (three tries of timeout each).
func CheckNTPServer(server string, timeout time.Duration) error {
	addr := net.JoinHostPort(server, "123")
	var last error
	for try := 0; try < 3; try++ {
		if last = sntpRequest(addr, timeout); last == nil {
			return nil
		}
	}
	return last
}

func sntpRequest(addr string, timeout time.Duration) error {
	conn, err := net.DialTimeout("udp", addr, timeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(timeout))
	// 48-byte client request: LI=0, VN=3, Mode=3
	req := make([]byte, 48)
	req[0] = 0x1b
	if _, err := conn.Write(req); err != nil {
		return err
	}
	resp := make([]byte, 128)
	n, err := conn.Read(resp)
	if err != nil {
		return err
	}
	if n < 48 || resp[0]&0x07 != 4 { // Mode 4: server
		return fmt.Errorf("no valid NTP answer from %s", addr)
	}
	return nil
}
