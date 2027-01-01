package drm

// sysfs.go shows a device in /sys as Linux does, which is where libdrm and
// Mesa learn what it is: dev/char/226:N leads to the card under its bus's
// device, with the PCI numbers, and class/drm lists it and its connectors.
// Never read back here.

import (
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"

	"burrow/kernel/fsattr"
)

// Bus is where the device sits.
type Bus struct {
	Path      string // in /sys/devices: "pci0000:00/0000:00:02.0"
	Subsystem string // "pci" or "platform"
	// What PCI says of it.
	Vendor, Device, SubVendor, SubDevice uint16
	Class                                uint32
	Revision                             uint8
}

// SysTree is what /sys's tree must do (memfs.FS).
type SysTree interface {
	MkdirAll(name string, mode fs.FileMode, mtime time.Time) error
	WriteFile(name string, data []byte, mode fs.FileMode, mtime time.Time) error
	Symlink(target, name string, n fsattr.New) error
}

// sysWriter writes until something fails.
type sysWriter struct {
	t   SysTree
	now time.Time
	err error
}

func (w *sysWriter) dir(name string) {
	if w.err == nil {
		w.err = w.t.MkdirAll(name, 0o755, w.now)
	}
}

func (w *sysWriter) file(name, text string) {
	if w.err == nil {
		w.err = w.t.WriteFile(name, []byte(text), 0o444, w.now)
	}
}

// link makes name, a path from the tree's top, lead to another such.
func (w *sysWriter) link(target, name string) {
	w.dir(path.Dir(name))
	if w.err == nil {
		up := strings.Repeat("../", strings.Count(name, "/"))
		w.err = w.t.Symlink(up+target, name, fsattr.New{Mode: 0o777, Mtime: w.now})
	}
}

// ShowIn shows d in t, once.
func (d *Device) ShowIn(t SysTree) error {
	w := &sysWriter{t: t, now: time.Now()}
	b := d.info.Bus
	dev := "devices/" + b.Path
	w.dir(dev + "/drm")
	w.dir("bus/" + b.Subsystem)
	w.dir("class/drm")
	w.link("bus/"+b.Subsystem, dev+"/subsystem")
	slot := path.Base(b.Path)
	if b.Subsystem == "pci" {
		w.file(dev+"/uevent", fmt.Sprintf("DRIVER=%s\nPCI_CLASS=%X\nPCI_ID=%04X:%04X\nPCI_SUBSYS_ID=%04X:%04X\nPCI_SLOT_NAME=%s\n",
			d.info.Name, b.Class, b.Vendor, b.Device, b.SubVendor, b.SubDevice, slot))
		for name, v := range map[string]string{
			"vendor": fmt.Sprintf("0x%04x\n", b.Vendor), "device": fmt.Sprintf("0x%04x\n", b.Device),
			"subsystem_vendor": fmt.Sprintf("0x%04x\n", b.SubVendor), "subsystem_device": fmt.Sprintf("0x%04x\n", b.SubDevice),
			"revision": fmt.Sprintf("0x%02x\n", b.Revision), "class": fmt.Sprintf("0x%06x\n", b.Class),
		} {
			w.file(dev+"/"+name, v)
		}
		w.link(dev, "bus/pci/devices/"+slot)
	} else {
		w.file(dev+"/uevent", fmt.Sprintf("DRIVER=%s\nMODALIAS=platform:%s\n", d.info.Name, strings.SplitN(slot, ".", 2)[0]))
	}
	d.showNode(w, dev, path.Base(d.CardName()), d.minor)
	if d.info.Render {
		d.showNode(w, dev, path.Base(d.RenderName()), renderMinor+d.minor)
	}
	d.showConnectors(w, dev)
	return w.err
}

func (d *Device) showNode(w *sysWriter, dev, name string, minor int) {
	node := dev + "/drm/" + name
	w.dir(node)
	w.file(node+"/dev", fmt.Sprintf("%d:%d\n", major, minor))
	w.file(node+"/uevent", fmt.Sprintf("MAJOR=%d\nMINOR=%d\nDEVNAME=dri/%s\nDEVTYPE=drm_minor\n", major, minor, name))
	w.link(dev, node+"/device")
	w.link("class/drm", node+"/subsystem")
	w.link(node, "class/drm/"+name)
	w.link(node, fmt.Sprintf("dev/char/%d:%d", major, minor))
}

func (d *Device) showConnectors(w *sysWriter, dev string) {
	card := path.Base(d.CardName())
	for _, c := range d.Connectors() {
		name := card + "-" + c.Name
		dir := dev + "/drm/" + card + "/" + name
		w.dir(dir)
		status := "disconnected\n"
		if c.Monitor.Connected {
			status = "connected\n"
		}
		var modes strings.Builder
		for _, m := range c.Monitor.Modes {
			modes.WriteString(text(m.Name[:]) + "\n")
		}
		w.file(dir+"/status", status)
		w.file(dir+"/modes", modes.String())
		w.file(dir+"/edid", string(c.Monitor.EDID))
		w.file(dir+"/connector_id", fmt.Sprintf("%d\n", c.ID))
		w.link(dir, "class/drm/"+name)
	}
}
