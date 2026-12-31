package v4l2

// sysfs.go shows the cameras in /sys as Linux does (W60-S07):
// class/video4linux/videoN with its name and number, and dev/char/81:N
// leading there. v4l2-ctl and v4l2-compliance read the uevent file to learn
// what kind of device they were given, and give up without it. Never read
// back here.

import (
	"fmt"
	"io/fs"
	"time"

	"burrow/kernel/fsattr"
)

const major = 81 // kernel/fs/devfs/numbers.go

// SysTree is what /sys's tree must do (memfs.FS).
type SysTree interface {
	MkdirAll(name string, mode fs.FileMode, mtime time.Time) error
	WriteFile(name string, data []byte, mode fs.FileMode, mtime time.Time) error
	Symlink(target, name string, n fsattr.New) error
	Remove(name string) error
}

var sys SysTree // numbersMu

// ShowIn has the cameras, those there are and those to come, shown in t.
func ShowIn(t SysTree) error {
	numbersMu.Lock()
	defer numbersMu.Unlock()
	sys = t
	for n, d := range numbers {
		if err := d.showLocked(n); err != nil {
			return err
		}
	}
	return nil
}

func sysNames(n int) (dir, link string) {
	return fmt.Sprintf("class/video4linux/video%d", n), fmt.Sprintf("dev/char/%d:%d", major, n)
}

func (d *Device) sysFiles(n int) map[string]string {
	return map[string]string{
		"name":   d.cam.Name() + "\n",
		"index":  "0\n",
		"dev":    fmt.Sprintf("%d:%d\n", major, n),
		"uevent": fmt.Sprintf("MAJOR=%d\nMINOR=%d\nDEVNAME=video%d\n", major, n, n),
	}
}

// showLocked writes camera n's files (numbersMu held).
func (d *Device) showLocked(n int) error {
	if sys == nil {
		return nil
	}
	now := time.Now()
	dir, link := sysNames(n)
	for _, p := range []string{dir, "dev/char"} {
		if err := sys.MkdirAll(p, 0o755, now); err != nil {
			return err
		}
	}
	for name, text := range d.sysFiles(n) {
		if err := sys.WriteFile(dir+"/"+name, []byte(text), 0o444, now); err != nil {
			return err
		}
	}
	return sys.Symlink("../../"+dir, link, fsattr.New{Mode: 0o777, Mtime: now})
}

// hideLocked takes them away (numbersMu held).
func (d *Device) hideLocked(n int) {
	if sys == nil {
		return
	}
	dir, link := sysNames(n)
	sys.Remove(link)
	for name := range d.sysFiles(n) {
		sys.Remove(dir + "/" + name)
	}
	sys.Remove(dir)
}
