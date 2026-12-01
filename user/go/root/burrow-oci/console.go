package main

// console.go - a container's terminal (process.terminal): a new
// pseudo-terminal pair, its master sent to --console-socket with
// SCM_RIGHTS (conmon or podman holds it), its slave made the process's
// controlling terminal and stdin, stdout and stderr in a session of its
// own, at consoleSize. Never keeps the master: the process must not hold
// its own terminal's other end. Docs: WAVE-41-oci-podman.md (S05).

import (
	"fmt"
	"net"
	"os"
	"syscall"
	"unsafe"

	"burrow/user/go/root/burrow-oci/spec"
)

const (
	tiocgptn   = 0x80045430
	tiocsptlck = 0x40045431
	tiocsctty  = 0x540E
	tiocswinsz = 0x5414
)

func ioctl(fd, req, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg); e != 0 {
		return e
	}
	return nil
}

// openConsole makes the pair, sends the master to socketPath and returns
// the slave.
func openConsole(socketPath string, size *spec.Box) (*os.File, error) {
	if socketPath == "" {
		return nil, fmt.Errorf("process.terminal needs --console-socket")
	}
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer m.Close()
	var unlock, n int32
	if err := ioctl(m.Fd(), tiocsptlck, uintptr(unsafe.Pointer(&unlock))); err != nil {
		return nil, fmt.Errorf("unlockpt: %v", err)
	}
	if err := ioctl(m.Fd(), tiocgptn, uintptr(unsafe.Pointer(&n))); err != nil {
		return nil, fmt.Errorf("ptsname: %v", err)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	if size != nil {
		ws := [4]uint16{uint16(size.Height), uint16(size.Width)}
		ioctl(slave.Fd(), tiocswinsz, uintptr(unsafe.Pointer(&ws)))
	}
	if err := sendFd(socketPath, m); err != nil {
		slave.Close()
		return nil, fmt.Errorf("console socket %s: %v", socketPath, err)
	}
	return slave, nil
}

// sendFd passes f over the Unix socket at path, as runc's utils.SendFile.
func sendFd(path string, f *os.File) error {
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	defer c.Close()
	_, _, err = c.WriteMsgUnix([]byte(f.Name()), syscall.UnixRights(int(f.Fd())), nil)
	return err
}

// takeConsole makes slave the controlling terminal and stdio of a new
// session.
func takeConsole(slave *os.File) error {
	if _, err := syscall.Setsid(); err != nil {
		return fmt.Errorf("setsid: %v", err)
	}
	if err := ioctl(slave.Fd(), tiocsctty, 0); err != nil {
		return fmt.Errorf("TIOCSCTTY: %v", err)
	}
	for fd := 0; fd < 3; fd++ {
		if err := syscall.Dup3(int(slave.Fd()), fd, 0); err != nil {
			return err
		}
	}
	return slave.Close()
}
