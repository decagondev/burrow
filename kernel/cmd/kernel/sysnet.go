//go:build burrow

package main

// sysnet.go - /sys/class/net (W48-S05): a directory per interface of the
// first network namespace with the few files programs read beside
// /proc/net/dev: tx_queue_len (.NET's interface statistics), mtu, address,
// ifindex and type. lo is there from the mount; a card's directory comes
// when it joins the stack and goes when it leaves (netcards.go). Never a
// namespace's own view: a jail sees the first namespace's names here.
// Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S05).

import (
	"fmt"
	"sync"
	"time"

	"burrow/kernel/fs/memfs"
)

const (
	sysNetQueueLen = 1000  // Linux's default tx_queue_len
	sysNetLoMTU    = 65536 // lo's
	arphrdEther    = 1
	arphrdLoopback = 772
)

// sysNet is /sys's memfs once mounted, for the cards that come later.
var sysNet struct {
	mu    sync.Mutex
	m     *memfs.FS
	early map[string]map[string]string // cards that joined before /sys was mounted
}

// sysNetFiles is one interface's files, by name.
func sysNetFiles(index, mtu, kind int, mac string) map[string]string {
	return map[string]string{
		"tx_queue_len": fmt.Sprintf("%d\n", sysNetQueueLen),
		"mtu":          fmt.Sprintf("%d\n", mtu),
		"ifindex":      fmt.Sprintf("%d\n", index),
		"type":         fmt.Sprintf("%d\n", kind),
		"address":      mac + "\n",
	}
}

// addSysNet makes /sys/class/net with lo and keeps m for addSysCard.
func addSysNet(m *memfs.FS, now time.Time) error {
	sysNet.mu.Lock()
	sysNet.m = m
	early := sysNet.early
	sysNet.early = nil
	sysNet.mu.Unlock()
	for name, files := range early {
		if err := writeSysNet(name, files, now); err != nil {
			return err
		}
	}
	return writeSysNet("lo", sysNetFiles(1, sysNetLoMTU, arphrdLoopback, "00:00:00:00:00:00"), now)
}

// addSysCard shows a card that joined the stack; removeSysCard takes it away.
func addSysCard(name string, index, mtu int, mac string) error {
	return writeSysNet(name, sysNetFiles(index, mtu, arphrdEther, mac), time.Now())
}

func writeSysNet(name string, files map[string]string, now time.Time) error {
	sysNet.mu.Lock()
	defer sysNet.mu.Unlock()
	if sysNet.m == nil { // not mounted yet: addSysNet writes it
		if sysNet.early == nil {
			sysNet.early = map[string]map[string]string{}
		}
		sysNet.early[name] = files
		return nil
	}
	dir := "class/net/" + name
	if err := sysNet.m.MkdirAll(dir, 0o755, now); err != nil {
		return err
	}
	for file, text := range files {
		if err := sysNet.m.WriteFile(dir+"/"+file, []byte(text), 0o444, now); err != nil {
			return err
		}
	}
	return nil
}

func removeSysCard(name string) {
	sysNet.mu.Lock()
	defer sysNet.mu.Unlock()
	if sysNet.m == nil {
		delete(sysNet.early, name)
		return
	}
	dir := "class/net/" + name
	for file := range sysNetFiles(0, 0, 0, "") {
		sysNet.m.Remove(dir + "/" + file)
	}
	sysNet.m.Remove(dir)
}
