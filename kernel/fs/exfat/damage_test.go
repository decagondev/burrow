package exfat

// damage_test.go - volumes Burrow did not leave whole or did not make: sets
// laid out as other systems lay them, sets with a wrong checksum, a disk
// that fails half way, and random damage.

import (
	"errors"
	"io/fs"
	"math/rand"
	"strings"
	"syscall"
	"testing"
)

// TestForeignSets: a set another system laid across two sectors is moved
// before it is changed, and entries past the end marker stay unseen.
func TestForeignSets(t *testing.T) {
	f, d := volume(t, 8<<20, 4096)
	must(t, f.WriteFile("a", []byte("aaa"), 0, when))
	n, _ := f.lookup("a")
	root := f.offsetOf(f.root.first)
	from, to := root+int64(n.slot)*entryBytes, root+15*entryBytes
	set := append([]byte(nil), d.b[from:from+int64(len(n.set))]...)
	for i := int64(n.slot); i < 15; i++ {
		d.b[root+i*entryBytes] = typeUnused
	}
	copy(d.b[to:], set)
	d.b[to+int64(len(set))+entryBytes] = typeFile // one slot past the end marker
	f, err := MountRW(d)
	must(t, err)
	if n, _ = f.lookup("a"); n == nil || n.slot != 15 {
		t.Fatal("the test's own set was not found")
	}
	must(t, f.WriteFile("a", []byte("bbbb"), 0, when))
	if n.slot%16 == 15 {
		t.Error("the set still lies across two sectors")
	}
	for i := 0; i < 8; i++ { // past the old end
		must(t, f.WriteFile(strings.Repeat("n", 20+i), nil, 0, when))
	}
	f, err = MountRW(d)
	must(t, err)
	ents, err := fs.ReadDir(f, ".")
	if err != nil || len(ents) != 9 || string(mustRead(t, f, "a")) != "bbbb" {
		t.Errorf("%d entries, %v", len(ents), err)
	}
}

// TestDamagedSet: a set with a wrong checksum is not shown and not lost.
func TestDamagedSet(t *testing.T) {
	f, d := volume(t, 8<<20, 4096)
	must(t, f.Mkdir("dir", 0, when))
	must(t, f.WriteFile("dir/a", []byte("a"), 0, when))
	p, _ := f.lookup("dir")
	n, _ := f.lookup("dir/a")
	at := f.offsetOf(p.first) + int64(n.slot)*entryBytes + feModified
	d.b[at]++
	f, err := MountRW(d)
	must(t, err)
	if _, err := f.Stat("dir/a"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a damaged set: %v", err)
	}
	must(t, f.WriteFile("dir/b", nil, 0, when))
	must(t, f.Remove("dir/b"))
	if err := f.Remove("dir"); !errors.Is(err, syscall.ENOTEMPTY) {
		t.Errorf("removing a directory with a damaged set: %v", err)
	}
	d.b[at]--
	f, err = MountRW(d)
	must(t, err)
	if string(mustRead(t, f, "dir/a")) != "a" {
		t.Error("the set was written over")
	}
}

// TestFailedWrite: after a write error nothing more is written.
func TestFailedWrite(t *testing.T) {
	d := &memDisk{b: make([]byte, 8<<20)}
	must(t, Format(d, 8<<20, Options{ClusterBytes: 4096}))
	bad := &failing{memDisk: d, left: 3}
	f, err := MountRW(bad)
	must(t, err)
	for i := 0; i < 3 && err == nil; i++ {
		err = f.WriteFile("a", make([]byte, 5000), 0, when)
	}
	if err == nil {
		t.Fatal("no write failed")
	}
	bad.left = 1000
	if err := f.WriteFile("b", nil, 0, when); !errors.Is(err, syscall.EIO) {
		t.Errorf("a write after a failed one: %v", err)
	}
	if f.Sync() == nil {
		t.Error("a sync after a failed write says nothing")
	}
	if f.Sync() != nil {
		t.Error("and says it again and again")
	}
}

type failing struct {
	*memDisk
	left int
}

func (d *failing) WriteAt(p []byte, off int64) (int, error) {
	if d.left--; d.left < 0 {
		return 0, errors.New("the stick is gone")
	}
	return d.memDisk.WriteAt(p, off)
}

// TestDamagedVolumes: random damage gives an error or some tree, never a
// panic, a hang or a huge allocation.
func TestDamagedVolumes(t *testing.T) {
	f, d := volume(t, 2<<20, 4096)
	must(t, f.Mkdir("d", 0, when))
	for i := 0; i < 30; i++ {
		must(t, f.WriteFile("d/"+strings.Repeat("f", i+1), make([]byte, i*3000), 0, when))
	}
	must(t, f.Sync())
	used := int64(f.clusters-f.free) * f.clusterBytes
	mounted := 0
	for seed := int64(0); seed < 400; seed++ {
		r := rand.New(rand.NewSource(seed))
		img := append([]byte(nil), d.b...)
		for i := 0; i < 1+r.Intn(20); i++ {
			switch r.Intn(12) {
			case 0: // the boot sector, its checksum made right again
				img[bsVolumeLength+r.Intn(bsBootCode-bsVolumeLength)] = byte(r.Int())
				sum := bootChecksum(img[:11*formatSector])
				for i := 11 * formatSector; i < 12*formatSector; i += 4 {
					le.PutUint32(img[i:], sum)
				}
			case 1, 2:
				img[f.fatStart+r.Int63n(2048)] = byte(r.Int())
			default:
				img[f.heapStart+r.Int63n(used)] = byte(r.Int())
			}
		}
		// sets that are wrong and say they are right get past the checksum
		for at := f.heapStart; at < f.heapStart+used; at += entryBytes {
			if n := (int64(img[at+feCount]) + 1) * entryBytes; img[at] == typeFile && at+n < int64(len(img)) && r.Intn(4) == 0 {
				img[at+entryBytes+seFlags+r.Int63n(entryBytes-1)] = byte(r.Int())
				le.PutUint16(img[at+feChecksum:], setChecksum(img[at:at+n]))
			}
		}
		g, err := MountRW(&memDisk{b: img})
		if err != nil {
			continue
		}
		mounted++
		fs.WalkDir(g, ".", func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				fs.ReadFile(g, p)
			}
			return nil
		})
		g.WriteFile("d/new", make([]byte, 9000), 0, when)
		g.Remove("d/fff")
		g.Rename("d/ffff", "d/fffff")
		g.Sync()
	}
	if mounted < 50 {
		t.Errorf("only %d of 400 volumes mounted: the damage is too great to test anything", mounted)
	}
}
