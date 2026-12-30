package main

// rootfs.go - the container's tree, built by its init in its own mount
// namespace before pivot_root: the whole tree made a slave (or what
// rootfsPropagation says), the root bound on itself, each mount of the
// config in order at a target resolved inside the root (a link is
// followed as if the root were "/"), the default devices bound from the
// host's /dev (Burrow opens device nodes only in devfs), /dev's links;
// then pivot_root(".", ".") and the old root detached. Never mounts a
// target outside the root. Docs: WAVE-41-oci-podman.md (S05).

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"burrow/user/go/root/burrow-oci/spec"
)

var defaultDevices = []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/random", "/dev/urandom", "/dev/tty"}

var devLinks = [][2]string{{"/proc/self/fd", "/dev/fd"}, {"/proc/self/fd/0", "/dev/stdin"},
	{"/proc/self/fd/1", "/dev/stdout"}, {"/proc/self/fd/2", "/dev/stderr"}}

// resolveIn is p inside root with every link followed as if root were
// "/": the path to mount on, never above root.
func resolveIn(root, p string) (string, error) {
	todo := strings.Split(strings.Trim(p, "/"), "/") // not cleaned: ".." after a link is taken after it
	done := ""
	for links := 0; len(todo) > 0; {
		name := todo[0]
		todo = todo[1:]
		if name == "" || name == "." {
			continue
		}
		if name == ".." {
			done = path.Dir("/" + done)[1:]
			continue
		}
		next := path.Join(done, name)
		target, err := os.Readlink(filepath.Join(root, next))
		if err != nil { // not a link, or not there yet
			done = next
			continue
		}
		if links++; links > 40 {
			return "", fmt.Errorf("%s: too many links", p)
		}
		if strings.HasPrefix(target, "/") {
			done = ""
		}
		todo = append(strings.Split(strings.Trim(target, "/"), "/"), todo...)
	}
	return filepath.Join(root, done), nil
}

func mount(src, dst, kind string, flags uintptr, data string) error {
	if err := syscall.Mount(src, dst, kind, flags, data); err != nil {
		return fmt.Errorf("mount %s on %s (%s): %v", src, dst, kind, err)
	}
	return nil
}

// remountBind changes a bind's flags. In a user namespace the flags its
// source had may not be cleared (EPERM): they are kept then, as runc does.
func remountBind(dst string, flags uintptr) error {
	err := syscall.Mount("", dst, "", spec.MsRemount|spec.MsBind|flags, "")
	if err == syscall.EPERM {
		var st syscall.Statfs_t
		if syscall.Statfs(dst, &st) == nil {
			const kept = spec.MsRdonly | spec.MsNosuid | spec.MsNodev | spec.MsNoexec // statfs's ST_* are the same bits
			err = syscall.Mount("", dst, "", spec.MsRemount|spec.MsBind|flags|uintptr(st.Flags)&kept, "")
		}
	}
	if err != nil {
		return fmt.Errorf("remount %s (%#x): %v", dst, flags, err)
	}
	return nil
}

// prepareRoot binds the root on itself under the propagation asked for.
func prepareRoot(rootfs, propagation string) error {
	prop, err := spec.RootPropagation(propagation)
	if err != nil {
		return err
	}
	if err := mount("", "/", "", prop, ""); err != nil {
		return err
	}
	return mount(rootfs, rootfs, "", spec.MsBind|spec.MsRec, "")
}

// mountAll makes the config's mounts inside rootfs.
func mountAll(rootfs string, steps []spec.Step) error {
	for _, s := range steps {
		dst, err := resolveIn(rootfs, s.Target)
		if err != nil {
			return err
		}
		if err := mountPoint(s, dst); err != nil {
			return err
		}
		var saved []saveEntry
		if s.CopyUp {
			saved = snapshot(dst)
		}
		if err := mount(s.Source, dst, s.Type, s.Flags, s.Data); err != nil {
			return err
		}
		if s.Remount != 0 {
			if err := remountBind(dst, s.Remount); err != nil {
				return err
			}
		}
		for _, p := range s.Props {
			if err := mount("", dst, "", p, ""); err != nil {
				return err
			}
		}
		if err := restore(dst, saved); err != nil {
			return fmt.Errorf("tmpcopyup %s: %v", s.Target, err)
		}
	}
	return nil
}

// mountPoint makes dst: a file for a bind of a file, else a directory.
func mountPoint(s spec.Step, dst string) error {
	if s.Bind {
		if st, err := os.Stat(s.Source); err == nil && !st.IsDir() {
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if f, err := os.OpenFile(dst, os.O_CREATE|os.O_RDONLY, 0o644); err == nil {
				f.Close()
			}
			return nil
		}
	}
	return os.MkdirAll(dst, 0o755)
}

// devices makes the config's nodes (makeDevice) and binds the default ones
// from the host's /dev, then makes /dev's links, unless /dev itself is a
// bind of the host's.
func devices(rootfs string, steps []spec.Step, extra []spec.Device) error {
	for _, s := range steps {
		if s.Target == "/dev" && s.Bind {
			return nil
		}
	}
	for _, d := range extra {
		if err := makeDevice(rootfs, d); err != nil {
			return err
		}
	}
	for _, n := range defaultDevices {
		dst, err := resolveIn(rootfs, n)
		if err != nil {
			return err
		}
		if _, err := os.Stat(n); err != nil {
			return fmt.Errorf("device %s: not on Burrow's /dev: %v", n, err)
		}
		if err := mountPoint(spec.Step{Bind: true, Source: n}, dst); err != nil {
			return err
		}
		if err := mount(n, dst, "", spec.MsBind, ""); err != nil {
			return err
		}
	}
	links := devLinks
	if st, err := os.Stat(filepath.Join(rootfs, "dev/pts")); err == nil && st.IsDir() {
		links = append(links, [2]string{"pts/ptmx", "/dev/ptmx"})
	}
	for _, l := range links {
		if err := os.Symlink(l[0], filepath.Join(rootfs, l[1])); err != nil && !os.IsExist(err) {
			return fmt.Errorf("link %s: %v", l[1], err)
		}
	}
	return nil
}

// makeDevice makes one of linux.devices: bound from the host's /dev when
// Burrow has that device there with the same number, else made with
// mknod, as runc makes them (such a node opens only if devfs has it).
func makeDevice(rootfs string, d spec.Device) error {
	dst, err := resolveIn(rootfs, d.Path)
	if err != nil {
		return err
	}
	kind, ok := map[string]uint32{"c": syscall.S_IFCHR, "u": syscall.S_IFCHR, "b": syscall.S_IFBLK, "p": syscall.S_IFIFO}[d.Type]
	if !ok {
		return fmt.Errorf("device %s: type %q", d.Path, d.Type)
	}
	num := mkdev(uint32(d.Major), uint32(d.Minor))
	var st syscall.Stat_t
	if syscall.Stat(d.Path, &st) == nil && st.Rdev == num && st.Mode&syscall.S_IFMT == kind {
		if err := mountPoint(spec.Step{Bind: true, Source: d.Path}, dst); err != nil {
			return err
		}
		return mount(d.Path, dst, "", spec.MsBind, "")
	}
	mode := uint32(0o666)
	if d.FileMode != nil {
		mode = *d.FileMode & 0o7777
	}
	os.MkdirAll(filepath.Dir(dst), 0o755)
	os.Remove(dst)
	if err := syscall.Mknod(dst, kind|mode, int(num)); err != nil {
		return fmt.Errorf("device %s: mknod: %v", d.Path, err)
	}
	if err := os.Chmod(dst, os.FileMode(mode&0o777)); err != nil {
		return err
	}
	uid, gid := -1, -1
	if d.UID != nil {
		uid = int(*d.UID)
	}
	if d.GID != nil {
		gid = int(*d.GID)
	}
	return os.Lchown(dst, uid, gid)
}

// mkdev is Linux's dev_t (glibc's makedev).
func mkdev(major, minor uint32) uint64 {
	ma, mi := uint64(major), uint64(minor)
	return mi&0xff | ma&0xfff<<8 | mi&^0xff<<12 | ma&^0xfff<<32
}

// pivot makes rootfs "/" and detaches the old root.
func pivot(rootfs string) error {
	if err := syscall.Chdir(rootfs); err != nil {
		return err
	}
	if err := syscall.PivotRoot(".", "."); err != nil {
		return fmt.Errorf("pivot_root %s: %v", rootfs, err)
	}
	if err := mount("", ".", "", spec.MsSlave|spec.MsRec, ""); err != nil { // its unmount must not reach the host
		return err
	}
	if err := syscall.Unmount(".", syscall.MNT_DETACH); err != nil {
		return fmt.Errorf("detach the old root: %v", err)
	}
	return syscall.Chdir("/")
}

// maskAndProtect hides maskedPaths (/dev/null on a file, an empty
// read-only tmpfs on a directory) and makes readonlyPaths read-only.
func maskAndProtect(masked, readonly []string) error {
	for _, p := range masked {
		st, err := os.Stat(p)
		switch {
		case os.IsNotExist(err):
			continue
		case err != nil:
			return err
		case st.IsDir():
			err = mount("tmpfs", p, "tmpfs", spec.MsRdonly, "")
		default:
			err = mount("/dev/null", p, "", spec.MsBind, "")
		}
		if err != nil {
			return err
		}
	}
	for _, p := range readonly {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			continue
		}
		if err := mount(p, p, "", spec.MsBind|spec.MsRec, ""); err != nil {
			return err
		}
		if err := remountBind(p, spec.MsRdonly); err != nil {
			return err
		}
	}
	return nil
}
