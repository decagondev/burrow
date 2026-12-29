package jbd2

// jbd2_test.go - what Writer lays out, Load must find: random transactions
// in a small log that goes round, cut off at any of their blocks. That
// Linux and e2fsck read them too is tested where a volume is around them
// (fs/ext2, tests/regression/ext4_interop.sh).

import (
	"bytes"
	"fmt"
	"math/rand"
	"testing"
	"time"
)

type memLog [][]byte

func (m memLog) ReadLog(n uint32, b []byte) error { copy(b, m[n]); return nil }

func newLog(blocks, size int, kind uint32) memLog {
	m := make(memLog, blocks)
	for i := range m {
		m[i] = make([]byte, size)
	}
	s := m[0]
	be.PutUint32(s, magic)
	be.PutUint32(s[hType:], kind)
	be.PutUint32(s[sBlockSize:], uint32(size))
	be.PutUint32(s[sMaxLen:], uint32(blocks))
	be.PutUint32(s[sFirst:], 1)
	be.PutUint32(s[sSequence:], 1)
	copy(s[sUUID:], "0123456789abcdef")
	return m
}

func TestWhatIsWrittenIsFound(t *testing.T) {
	const size = 1024
	for _, v := range []struct{ sums, wide, v2 bool }{{}, {wide: true}, {sums: true}, {true, true, false}, {true, false, true}, {true, true, true}} {
		t.Run(fmt.Sprintf("%+v", v), func(t *testing.T) {
			r := rand.New(rand.NewSource(5))
			m := newLog(300, size, typeSuperV2)
			j, err := Load(m, size, 300)
			if err != nil {
				t.Fatal(err)
			}
			if v.v2 {
				j.incompat |= incompatCsumV2
			}
			w, err := NewWriter(j, v.sums, v.wide)
			if err != nil {
				t.Fatal(err)
			}
			m[0] = w.Super(false)
			disk := map[uint64][]byte{} // what the log's transactions make
			moved := 0
			for step := range 200 {
				var blocks []Block
				next := map[uint64][]byte{}
				for k, b := range disk {
					next[k] = b
				}
				used := map[uint64]bool{}
				for range r.Intn(120) {
					b := Block{uint64(r.Intn(400)), bytes.Repeat([]byte{byte(r.Int())}, size)}
					if r.Intn(4) == 0 {
						copy(b.Data, Magic[:])
					}
					if !used[b.Num] {
						blocks, next[b.Num], used[b.Num] = append(blocks, b), b.Data, true
					}
				}
				var revokes []uint64
				for k := range disk {
					if !used[k] && r.Intn(3) == 0 {
						revokes = append(revokes, k)
						delete(next, k)
					}
				}
				if !w.Fits(len(blocks), len(revokes)) {
					m[0] = w.Super(false)
					moved++
					for k := range next {
						if !used[k] {
							delete(next, k)
						}
					}
					disk, revokes = map[uint64][]byte{}, nil
				}
				body, commit := w.Transaction(blocks, revokes, time.Unix(int64(step), 0))
				cut := r.Intn(len(body) + 1)
				for i, b := range body {
					if i == cut {
						check(t, m, disk, "cut off")
					}
					m[b.At] = b.Data
				}
				check(t, m, disk, "without its commit")
				m[commit.At] = commit.Data
				disk = next
				check(t, m, disk, "whole")
			}
			if moved < 10 {
				t.Errorf("the log went round %d times", moved)
			}
			m[0] = w.Super(true)
			check(t, m, nil, "empty")
		})
	}
	if _, err := Load(newLog(300, size, typeSuperV2), size, 299); err == nil {
		t.Error("a log longer than its file")
	}
}

func check(t *testing.T, m memLog, want map[uint64][]byte, what string) {
	t.Helper()
	const size = 1024
	j, err := Load(m, size, uint32(len(m)))
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if len(j.Blocks) != len(want) {
		t.Fatalf("%s: %d blocks, want %d", what, len(j.Blocks), len(want))
	}
	for k, w := range j.Blocks {
		b := bytes.Clone(m[w.Log])
		if w.Escaped {
			copy(b, Magic[:])
		}
		if !bytes.Equal(b, want[k]) {
			t.Fatalf("%s: block %d differs", what, k)
		}
	}
}
