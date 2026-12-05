package procfs

// core.go - /proc/sys/kernel/core_pattern (W44-S05): where a core dump
// goes, kept by the Source (kernel/proc/corepattern.go) and written by
// root (mode 0644, root's). Never expands the pattern itself.
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S05).

import (
	"io/fs"

	"burrow/kernel/fsattr"
)

// CorePatterner is a Source that keeps core_pattern.
type CorePatterner interface {
	CorePattern() string
	SetCorePattern(v string) error
}

const (
	inoCorePattern  = inoSys + 70
	corePatternPath = "sys/kernel/core_pattern"
)

// corePatternNode is sys/kernel/core_pattern.
func (f *FS) corePatternNode() node {
	return f.file("core_pattern", 0o644, fsattr.Attr{Ino: inoCorePattern}, func() []byte {
		v := "core"
		if c, ok := f.src.(CorePatterner); ok {
			v = c.CorePattern()
		}
		return []byte(v + "\n")
	})
}

// writeCorePattern takes the new pattern ("" is the open's truncation).
func (f *FS) writeCorePattern(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	c, ok := f.src.(CorePatterner)
	if !ok {
		return &fs.PathError{Op: "write", Path: corePatternPath, Err: fs.ErrPermission}
	}
	if err := c.SetCorePattern(string(data)); err != nil {
		return &fs.PathError{Op: "write", Path: corePatternPath, Err: fs.ErrInvalid}
	}
	return nil
}
