//go:build burrow

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"strings"

	"burrow/kernel/block"
	"burrow/kernel/block/gpt"
	"burrow/kernel/fs/exfat"
	"burrow/kernel/fs/ext2"
	"burrow/kernel/fs/fat"
	"burrow/kernel/fs/memfs"
	"burrow/kernel/fs/ntfs"
	"burrow/kernel/klog"
)

// manifestMagic opens sector 1 of a Burrow boot disk (include/burrow/manifest.h).
const manifestMagic = "BRWMNFST"

// checkBootDisk reads the boot disk's manifest sector through the Go disk
// driver: proof that the block layer reads what the loader read (W8-S06).
// A UEFI image's boot disk is a GPT disk instead (W26-S04): its EFI system
// partition is named by its FAT label and never mounted (PIT-99; only its
// other partitions are mountData's, dataVolumes in bootparts.go). Since
// W27-S02 the boot disk may be on any interface (bootDisk).
func checkBootDisk(log *klog.Logger) {
	waitForBootDisk(log) // BUG-0082: a USB stick may attach after the drivers start
	name, d := bootDisk()
	if d == nil {
		log.Warnf("no boot disk among %v", orderedDisks())
		return
	}
	sector := make([]byte, d.SectorSize())
	if err := d.ReadSectors(1, sector); err != nil {
		log.Errorf("%s: %v", name, err)
		return
	}
	if bytes.HasPrefix(sector, []byte("EFI PART")) {
		checkGPTBootDisk(log, name, d)
		return
	}
	log.Infof("%s sector 1: boot manifest %q found", name, manifestMagic)
}

func checkGPTBootDisk(log *klog.Logger, name string, d block.Device) {
	tbl, err := gpt.Read(d)
	if err != nil {
		log.Errorf("%s: %v", name, err)
		return
	}
	esp, _ := tbl.ESP()
	fsys, err := fat.Mount(block.ReaderAt(esp.Device(d)))
	if err != nil {
		log.Errorf("%s: GPT, boot partition at LBA %d: %v", name, esp.First, err)
		return
	}
	log.Infof("%s: GPT, boot partition %q (FAT32, LBA %d-%d; not mounted)", name, fsys.Label, esp.First, esp.Last)
}

func listDisks(out io.Writer) {
	for _, n := range block.Names() {
		d, _ := block.Get(n)
		fmt.Fprintf(out, "%s %8d sectors of %d bytes (%d KiB)\n", n, d.Sectors(), d.SectorSize(),
			d.Sectors()*uint64(d.SectorSize())/1024)
	}
}

// homeLabel marks a volume (FAT, or ext2 since W19) as the user's home (W13-S05): it mounts at
// /home instead of /mnt. make run-dev attaches such a disk.
const homeLabel = "BURROWHOME"

// rootLabel marks an ext2 volume that becomes the root file system (W19-S06,
// make run-unix): its /bin, /etc and /home take the initrd's place; /tmp and
// /dev stay mounted over it, and since W41-S09 a fresh /run.
const rootLabel = "BURROWROOT"

// dataDisks are the labels of the program disks: where each mounts and the
// file of variables that joins the environment of every program the
// console runs (the Qt disk, W15-S02; the X disk, W16-S02; the network
// ports' disk, W24-S01; Python's, W29-S01; the toolchain's, ext2, W30-S01;
// GTK's, ext2, W32-S02; the developer tools', ext2, W34-S01; SDL's and the
// emulators', ext2, W40-S01; the user's own ROMs, which Burrow never
// ships: 86Box's VGA BIOS, Kickstarts, W40-S09; the Go toolchain's, ext2, W43-S01; the trimmed JDK's, ext2, W44-S06; the whole JDK's and
// OpenJDK's tests with jtreg, ext2, W45; the .NET SDK's and dotnet/runtime's tests, ext2, W48).
var dataDisks = map[string]struct{ point, env string }{
	"QTDATA":      {"opt/qt", "opt/qt/qt.env"},
	"X11DATA":     {"opt/x11", "opt/x11/x11.env"},
	"NETDATA":     {"opt/net", "opt/net/net.env"},
	"PYDATA":      {"opt/python", "opt/python/python.env"},
	"GCCDATA":     {"opt/gcc", "opt/gcc/gcc.env"},
	"PYDYN":       {"opt/pydyn", "opt/pydyn/pydyn.env"},
	"NODEDATA":    {"opt/node", "opt/node/node.env"},
	"GTKDATA":     {"opt/gtk", "opt/gtk/gtk.env"},                     // W32-S02
	"DEVDATA":     {"opt/dev", "opt/dev/dev.env"},                     // W34-S01
	"EMUDATA":     {"opt/emu", "opt/emu/emu.env"},                     // W40-S01
	"USERROMS":    {"opt/roms", "opt/roms/roms.env"},                  // W40-S09
	"PODDATA":     {"opt/pod", "opt/pod/pod.env"},                     // W41-S01
	"GODATA":      {"opt/go", "opt/go/go.env"},                        // W43-S01
	"JAVAMIN":     {"opt/java", "opt/java/java.env"},                  // W44-S06
	"JAVADATA":    {"opt/java", "opt/java/java.env"},                  // W45-S01
	"JAVASUITE":   {"opt/jtreg", "opt/jtreg/jtreg.env"},               // W45-S02: OpenJDK's tests, no variables
	"DOTNETDATA":  {"opt/dotnet", "opt/dotnet/dotnet.env"},            // W48-S01
	"RUSTDATA":    {"opt/rust", "opt/rust/rust.env"},                  // W54-S01
	"RUSTSRC":     {"opt/rust-src", "opt/rust-src/rust-src.env"},      // W54-S04: ripgrep and its crates, no variables
	"DOTNETSUITE": {"opt/dotnet-tests", "opt/dotnet-tests/suite.env"}, // W48-S04: dotnet/runtime's tests, no variables
}

// mountData mounts every data disk (hdb, and since W15-S06 the secondary
// channel's hdc and hdd) that holds FAT32 (W8-S07), read-write when the
// disk can be written (W13-S04), or ext2 (W19-S01; read-write since S02), at
// the place its label names: /home for the home disk (W13-S05), /opt/qt for
// the Qt disk (W15-S02), /mnt for the first other one, and /opt/x11 for the
// X disk (W16-S02). Since W23-S04 the virtio disks (vda..vdd) are mounted
// the same way, after the IDE ones; a label found on two disks is refused
// the second time (PIT-81), never mounted twice. Since W26-S05 the GPT boot
// disk's own data partitions (a USB stick's root and data volumes) come
// first. Since W27-S02 every disk of every driver is read for partitions
// (GPT or MBR) and each volume mounted by its label (dataVolumes). NTFS
// volumes come last (W56-S04, ntfsvolumes.go).
func (k *kernel) mountData(log *klog.Logger) {
	seen := map[string]string{}
	volumes, windows := takeNTFS(dataVolumes(log.With("block").Warnf))
	for _, v := range volumes {
		k.mountDisk(log, v.name, v.dev, seen)
	}
	k.mountNTFS(log, windows)
}

// volume is a data disk's file system and how to report it.
type volume struct {
	fsys        fs.FS
	label, mode string
	kind, shown string // the mount table's name for it, and the log's
}

// ext2CacheBytes is the cache of small reads each ext2 volume gets
// (block.Cache, BUG-0065); since W47-S02 a writable one keeps its small
// writes (inodes, directories, bitmaps) until ext2's Sync, writing early
// past ext2DirtyBytes.
const (
	ext2CacheBytes = 8 << 20
	ext2DirtyBytes = 4 << 20
)

// openVolume mounts what d holds: ext2, ext3 or ext4 (W57-S01, read-only
// where it has what fs/ext2 cannot write) when its superblock says so, exFAT
// or NTFS when its boot sector does (W56-S03, S04), else FAT32.
func openVolume(d block.Device) (volume, error) {
	r := block.ReaderAt(d)
	if ext2.Probe(r) {
		var e *ext2.FS
		var err error
		if w, isW := d.(block.Writer); isW {
			c := block.NewWriteBackCache(w, ext2CacheBytes, ext2DirtyBytes) // W47-S02
			e, err = ext2.MountRW(fatDisk{block.ReaderAt(c), block.WriterAt(c), c})
		} else {
			c := block.NewCache(d, ext2CacheBytes) // BUG-0065: ext2 reads its metadata again and again
			e, err = ext2.Mount(block.ReaderAt(c))
		}
		if err != nil {
			return volume{}, err
		}
		mode := "read-only"
		if e.Writable() {
			mode = "read-write"
		}
		return volume{fsys: e, label: e.Label, mode: mode, kind: e.Kind(), shown: e.Kind()}, nil
	}
	if exfat.Probe(r) {
		return openExfat(d, r)
	}
	if ntfs.Probe(r) {
		return openNTFS(d)
	}
	var fsys *fat.FS
	var err error
	mode := "read-only"
	if w, isW := d.(block.Writer); isW {
		fsys, err = fat.MountRW(fatDisk{r, block.WriterAt(w), w})
		mode = "read-write"
	} else {
		fsys, err = fat.Mount(r)
	}
	if err != nil {
		return volume{}, err
	}
	return volume{fsys: fsys, label: fsys.Label, mode: mode, kind: "fat32", shown: "FAT32"}, nil
}

// openExfat mounts an exFAT volume. Its writes go straight to the disk:
// their order is what a cut in the power leaves whole.
func openExfat(d block.Device, r io.ReaderAt) (volume, error) {
	var f *exfat.FS
	var err error
	if w, isW := d.(block.Writer); isW {
		f, err = exfat.MountRW(fatDisk{r, block.WriterAt(w), w})
	} else {
		f, err = exfat.Mount(r)
	}
	if err != nil {
		return volume{}, err
	}
	mode := "read-write"
	if f.ReadOnly() {
		mode = "read-only"
	}
	if f.Unclean() {
		mode += ", not unmounted cleanly last time: fsck.exfat can check it"
	}
	return volume{fsys: f, label: f.Label, mode: mode, kind: "exfat", shown: "exFAT"}, nil
}

func (k *kernel) mountDisk(base *klog.Logger, name string, d block.Device, seen map[string]string) {
	log := base.With("fat")
	switch r := block.ReaderAt(d); {
	case ext2.Probe(r):
		log = base.With("ext2")
	case exfat.Probe(r):
		log = base.With("exfat")
	}
	v, err := openVolume(d)
	if err != nil {
		log.Warnf("%s: %v", name, err)
		return
	}
	k.useCache(v) // W33-S01
	if first, dup := seen[v.label]; dup && v.label != "" {
		log.Errorf("%s: volume %q is on %s too: not mounted twice", name, v.label, first)
		return
	}
	seen[v.label] = name
	holdVolume(name, v) // W39-S01: mount(2) never opens it again
	point := "mnt"
	disk, isData := dataDisks[v.label]
	switch {
	case v.label == rootLabel && strings.HasPrefix(v.kind, "ext"): // W19-S06: the root disk, in the initrd's place
		if err := k.fs.Remount(".", v.fsys, v.kind); err != nil {
			log.Errorf("%s: mount /: %v", name, err)
			return
		}
		k.nameSource(".", name) // W42-S06: the root disk in mountinfo
		log.Infof("%s: %s volume %q mounted at / in place of the initrd (%s)", name, v.shown, v.label, v.mode)
		if k.cards != nil { // W42-S07: a lease taken before the root writes its resolv.conf now
			k.cards.rootMounted()
		}
		run := memfs.New() // W41-S09: /run is new at every boot, as Linux's tmpfs (podman's run state, login's /run/user)
		run.Chmod(".", 0o755)
		if err := k.fs.Mount("run", run, "tmpfs"); err != nil {
			log.Errorf("mount /run: %v", err)
		}
		return
	case v.label == homeLabel:
		point = "home"
	case isData:
		point = disk.point
	}
	if err := k.fs.Mount(point, v.fsys, v.kind); err != nil {
		log.Errorf("%s: mount /%s: %v", name, point, err)
		return
	}
	k.nameSource(point, name) // W42-S06
	log.Infof("%s: %s volume %q mounted at /%s (%s)", name, v.shown, v.label, point, v.mode)
	if isData {
		env := readEnv(k.fs, disk.env)
		k.env = append(k.env, env...)
		log.Infof("%s: %d variables for every program", disk.env, len(env))
	}
}

// readEnv reads KEY=VALUE lines (blank lines and # comments skipped).
func readEnv(fsys fs.FS, name string) []string {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil
	}
	var env []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" && !strings.HasPrefix(line, "#") && strings.Contains(line, "=") {
			env = append(env, line)
		}
	}
	return env
}

// fatDisk is a block.Writer as the Disk a writable mount needs (fat.Disk,
// ext2.Disk since W19-S02, exfat.Disk since W56-S03).
type fatDisk struct {
	io.ReaderAt
	io.WriterAt
	w block.Writer
}

func (d fatDisk) Flush() error { return d.w.Flush() }
