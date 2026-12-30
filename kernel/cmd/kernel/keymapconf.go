//go:build burrow

package main

// keymapconf.go - what the root's /etc says of this machine: its name
// (/etc/hostname, BUG-0313) and the console's keyboard layout (W56-S02): the
// root's /etc/vconsole.conf names it (KEYMAP=de), and its file is
// /usr/share/keymaps/<name>.bmap (scripts/keymaps.py). Without either the
// layout stays US; a name with no file is a warning, never a boot that
// stops. startx gives X the same one (user/x11/startx). Docs:
// docs/06-guides/DESKTOP.md, docs/04-plan/waves/WAVE-56-everyday-pieces.md.

import (
	"io/fs"

	"burrow/kernel/keymap"
)

const (
	vconsoleFile = "etc/vconsole.conf"
	keymapsDir   = "usr/share/keymaps/"
)

// loadHostname gives the machine /etc/hostname's name.
func (k *kernel) loadHostname() {
	if b, err := fs.ReadFile(k.fs, "etc/hostname"); err == nil && !k.procs.SetHostname(string(b)) {
		k.log.With("proc").Warnf("/etc/hostname: no name of 1 to 64 bytes; it stays burrow")
	}
}

func (k *kernel) loadKeymap() {
	conf, err := fs.ReadFile(k.fs, vconsoleFile)
	if err != nil {
		return
	}
	name := keymap.NameFrom(string(conf))
	if name == "" || name == "us" {
		return
	}
	log := k.log.With("console")
	b, err := fs.ReadFile(k.fs, keymapsDir+name+".bmap")
	if err != nil {
		log.Warnf("/%s: no keyboard layout %q (%v); it stays US", vconsoleFile, name, err)
		return
	}
	m, err := keymap.Parse(b)
	if err != nil {
		log.Warnf("/%s%s.bmap: %v; the layout stays US", keymapsDir, name, err)
		return
	}
	keymap.Use(m)
	log.Infof("keyboard layout %s", name)
}
