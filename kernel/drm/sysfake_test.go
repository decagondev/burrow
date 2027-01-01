package drm

import (
	"io/fs"
	"time"

	"burrow/kernel/fsattr"
)

// sysFake is a SysTree: what each name holds or leads to.
type sysFake map[string]string

func (sysFake) MkdirAll(string, fs.FileMode, time.Time) error { return nil }
func (s sysFake) WriteFile(name string, b []byte, _ fs.FileMode, _ time.Time) error {
	s[name] = string(b)
	return nil
}
func (s sysFake) Symlink(target, name string, _ fsattr.New) error {
	s[name] = "-> " + target
	return nil
}
