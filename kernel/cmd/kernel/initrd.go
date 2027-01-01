//go:build burrow

package main

import (
	"io"
	"io/fs"
	"strconv"

	"burrow/kernel/arch/amd64"
	"burrow/kernel/audit"
	"burrow/kernel/bootinfo"
	"burrow/kernel/fs/devfs"
	"burrow/kernel/fs/memfs"
	"burrow/kernel/fs/tarfs"
	"burrow/kernel/klog"
	"burrow/kernel/lattrace"
	"burrow/kernel/random"
	"burrow/kernel/vfs"
)

// The groups that own the framebuffer and the input devices (W40-S10), as
// Debian numbers video and Arch numbers input; scripts/mkroot.py's
// /etc/group names them.
const (
	gidAudio = 29
	gidVideo = 44
	gidInput = 97

	// Linux gives cameras to video too. Here a user who may be seen is not
	// thereby one who may read the screen, so they have their own (W60-S07)
	gidCamera = 98
	// A render node draws and shows nothing, so it is not video's (W61-S03)
	gidRender = 105
)

// mountFiles builds the file tree: the initrd at /, a ramfs at /tmp and
// devfs at /dev with the standard devices (drivers add theirs through
// driver.Env.Dev). console is where /dev/console writes go.
func (k *kernel) mountFiles(console io.Writer) *devfs.FS {
	k.fs = vfs.New()
	dev := devfs.New()
	// W40-S10: Linux's groups for the screen and the input devices, so a
	// user in video and input (scripts/mkroot.py) runs SDL on the console
	// and makes a pad through uinput
	dev.Group("fb0", gidVideo)
	dev.Group("dsp", gidAudio) // W60-S04: who may listen to the microphone (sound.DSPMode)
	dev.Group("dsp1", gidAudio)
	for i := range 8 { // W60-S07: cameras (v4l2.DevMode)
		dev.Group("video"+strconv.Itoa(i), gidCamera)
	}
	for i := range 4 { // W61-S03: graphics cards (drmcards.go)
		dev.Group("dri/card"+strconv.Itoa(i), gidVideo)
		dev.Group("dri/renderD"+strconv.Itoa(128+i), gidRender)
	}
	dev.Group("input/", gidInput)
	dev.Group("uinput", gidInput)
	dev.Register("null", devfs.Null{}, 0o666)
	dev.Register("zero", devfs.Zero{}, 0o666)
	dev.Register("full", devfs.Full{}, 0o666)    // W41-S05
	dev.Register("net/tun", devfs.Null{}, 0o666) // W41-S09: listed here; proc opens it (proc/tun.go)
	dev.AddDir("shm", fs.ModeSticky|0o777)       // W52-S03: POSIX shm's names (proc/shm.go), which podman's --ipc=host binds
	dev.AddDir("mqueue", fs.ModeSticky|0o777)    // W58-S08: podman binds it once /proc/filesystems has the type
	dev.Register("console", devfs.WriteOnly{Writer: console}, 0o620)
	dev.Register("random", random.Kernel, 0o666) // W37-S01: ChaCha20, seeded from the CPU
	dev.Register("urandom", random.Kernel, 0o666)
	dev.Register("lattrace", lattrace.New(amd64.LatTracer{}), 0o666) // W25-S01: the round trip's steps
	k.audit = audit.New(nil)
	dev.Register("audit", audit.Device{L: k.audit}, 0o600) // W37-S02: root's alone
	for _, name := range []string{"tty", "tty0", "tty1"} { // listed here; proc opens the terminal (W14-S08)
		dev.Register(name, devfs.WriteOnly{Writer: console}, 0o620)
	}
	for name, target := range map[string]string{ // BUG-0086: as Linux's udev makes them
		"stdin": "/proc/self/fd/0", "stdout": "/proc/self/fd/1", "stderr": "/proc/self/fd/2", "fd": "/proc/self/fd",
	} {
		dev.Link(name, target)
	}
	k.fs.Mount(".", mountInitrd(k.modules, k.log.With("initrd")), "tarfs")
	tmp := memfs.New()
	tmp.Chmod(".", fs.ModeSticky|0o777) // W19-S04: anyone may create in /tmp, only owners delete
	k.fs.Mount("tmp", tmp, "ramfs")
	k.fs.Mount("dev", dev, "devfs")
	return dev
}

// mountInitrd indexes the "initrd" boot module in place (W8-S02). With no
// initrd (regression images) the kernel runs on with an empty tree.
func mountInitrd(mods []bootinfo.Module, log *klog.Logger) *memfs.FS {
	m, ok := bootinfo.Find(mods, "initrd")
	if !ok {
		log.Warnf("no initrd module: empty root")
		return memfs.New()
	}
	fsys, err := tarfs.New(moduleBytes(m))
	if err != nil {
		log.Errorf("%v: empty root", err)
		return memfs.New()
	}
	files, dirs, size := fsys.Counts()
	log.Infof("tarfs: %d files, %d directories, %d bytes", files, dirs, size)
	return fsys
}
