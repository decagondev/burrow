package cgroup

// dir.go - the cgroup2 file system's directories and files as io/fs
// sees them (W39-S04), and the cpu controller's files: cpu.weight,
// cpu.weight.nice and cpu.max are kept here and cpu.stat read through
// CPUStat; S05 gives them to the nucleus. Docs: docs/04-plan/waves/WAVE-39-jails.md.

import (
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type dir struct {
	f     FS
	g     *Group
	name  string
	ents  []fs.DirEntry
	ready bool
}

func (d *dir) Read([]byte) (int, error) { return 0, syscall.EISDIR }
func (d *dir) Close() error             { return nil }
func (d *dir) Stat() (fs.FileInfo, error) {
	return info{name: d.name, mode: fs.ModeDir | 0o755, a: d.g.id}, nil
}

// ReadDir lists the groups below and the files, n at a time.
func (d *dir) ReadDir(n int) ([]fs.DirEntry, error) {
	if !d.ready {
		d.ready = true
		for _, k := range d.g.Kids() {
			d.ents = append(d.ents, fs.FileInfoToDirEntry(info{name: k.name, mode: fs.ModeDir | 0o755, a: k.id}))
		}
		for _, file := range d.g.Files() {
			d.ents = append(d.ents, fs.FileInfoToDirEntry(info{name: file, mode: fileMode(file), a: d.g.id, file: file}))
		}
	}
	if n <= 0 {
		out := d.ents
		d.ents = nil
		return out, nil
	}
	if len(d.ents) == 0 {
		return nil, io.EOF
	}
	k := min(n, len(d.ents))
	out := d.ents[:k]
	d.ents = d.ents[k:]
	return out, nil
}

// fileMode is 0444 for a file only read, else 0644.
func fileMode(file string) fs.FileMode {
	if strings.HasSuffix(file, ".current") || strings.HasSuffix(file, ".events") || strings.HasSuffix(file, ".stat") ||
		file == "cgroup.controllers" || file == "memory.peak" {
		return 0o444
	}
	return 0o644
}

type content struct {
	name string
	id   int
	r    *strings.Reader
}

func (c *content) Read(b []byte) (int, error) { return c.r.Read(b) }
func (c *content) Close() error               { return nil }
func (c *content) Stat() (fs.FileInfo, error) {
	return info{name: c.name, mode: fileMode(c.name), a: c.id, file: c.name}, nil
}

type info struct {
	name string
	mode fs.FileMode
	a    int
	file string
}

func (i info) Name() string       { return i.name }
func (i info) Size() int64        { return 0 }
func (i info) Mode() fs.FileMode  { return i.mode }
func (i info) ModTime() time.Time { return time.Time{} }
func (i info) IsDir() bool        { return i.mode.IsDir() }
func (i info) Sys() any           { return attr(i.a, i.file) }

// CPUStat is cpu.stat's source (S05: the nucleus's counts); nil reads 0.
var CPUStat func(g *Group) (usageUsec, throttled, throttledUsec int64)

func cpuContent(s Stats, file string) string {
	switch file {
	case "cpu.weight":
		return fmt.Sprintf("%d\n", s.CPU.Weight)
	case "cpu.weight.nice":
		return fmt.Sprintf("%d\n", weightToNice(s.CPU.Weight))
	case "cpu.max":
		q := "max"
		if s.CPU.Quota != Max {
			q = strconv.FormatInt(s.CPU.Quota, 10)
		}
		return fmt.Sprintf("%s %d\n", q, s.CPU.Period)
	}
	return ""
}

// cpuStat is cpu.stat for g.
func cpuStat(g *Group) string {
	var use, n, t int64
	if CPUStat != nil {
		use, n, t = CPUStat(g)
	}
	return fmt.Sprintf("usage_usec %d\nuser_usec %d\nsystem_usec 0\nnr_periods 0\nnr_throttled %d\nthrottled_usec %d\n", use, use, n, t)
}

func (f FS) cpuControl(g *Group, file, v string) (bool, error) {
	t := f.Tree
	switch file {
	case "cpu.weight":
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 10000 {
			return true, syscall.EINVAL
		}
		t.mu.Lock()
		g.cpu.Weight = n
		t.mu.Unlock()
	case "cpu.weight.nice":
		n, err := strconv.Atoi(v)
		if err != nil || n < -20 || n > 19 {
			return true, syscall.EINVAL
		}
		t.mu.Lock()
		g.cpu.Weight = niceToWeight(n)
		t.mu.Unlock()
	case "cpu.max":
		w := strings.Fields(v)
		if len(w) == 0 || len(w) > 2 {
			return true, syscall.EINVAL
		}
		q, err := parseLimit(w[0], false)
		p := g.Stats().CPU.Period
		if err == nil && len(w) == 2 {
			p, err = strconv.ParseInt(w[1], 10, 64)
		}
		if err != nil || p < 1000 || p > 1000000 || q != Max && q < 1000 {
			return true, syscall.EINVAL
		}
		t.mu.Lock()
		g.cpu.Quota, g.cpu.Period = q, p
		t.mu.Unlock()
	default:
		return false, syscall.EINVAL
	}
	if OnCPU != nil {
		OnCPU(g)
	}
	return true, nil
}

// OnCPU is told when a group's cpu settings change (S05: to the nucleus).
var OnCPU func(g *Group)

// CPU is g's cpu settings.
func (g *Group) CPU() CPUSettings { return g.Stats().CPU }

// niceToWeight is Linux's sched_prio_to_weight scaled to cgroup v2's 1..10000 (100 at nice 0).
func niceToWeight(nice int) int {
	w := prioWeight[nice+20]
	return max(1, min(10000, (w*100+512)/1024))
}

func weightToNice(weight int) int {
	best, d := 0, 1<<30
	for n := -20; n <= 19; n++ {
		if x := abs(niceToWeight(n) - weight); x < d {
			best, d = n, x
		}
	}
	return best
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// prioWeight is Linux's sched_prio_to_weight, nice -20 to 19.
var prioWeight = [40]int{88761, 71755, 56483, 46273, 36291, 29154, 23254, 18705, 14949, 11916,
	9548, 7620, 6100, 4904, 3906, 3121, 2501, 1991, 1586, 1277,
	1024, 820, 655, 526, 423, 335, 272, 215, 172, 137,
	110, 87, 70, 56, 45, 36, 29, 23, 18, 15}
