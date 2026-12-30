//go:build burrow

package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"burrow/kernel/tty"
	"burrow/kernel/vfs"
)

// withEnv is base with each KEY=VALUE of extra in place of base's KEY, or
// added: a data disk's .env may change PATH (W16-S04: dwm starts st and
// dmenu_run by name), and getenv takes the first match, so no duplicates.
func withEnv(base, extra []string) []string {
	env := append([]string(nil), base...)
	for _, kv := range extra {
		key, _, _ := strings.Cut(kv, "=")
		i := slices.IndexFunc(env, func(e string) bool { return strings.HasPrefix(e, key+"=") })
		if i >= 0 {
			env[i] = kv
		} else {
			env = append(env, kv)
		}
	}
	return env
}

// runProgram starts a user program in the foreground, like a shell: the
// terminal belongs to its process group until it exits.
func runProgram(k *kernel, args []string, out io.Writer) { runWithTerm(k, args, out, "dumb") }

// runWithTerm is runProgram with the terminal type a program is told:
// "dumb" for the console's run and sh, "linux" for the boot's login (W34-S04:
// a login's editors use the console's VT subset, gfx/vt.go).
func runWithTerm(k *kernel, args []string, out io.Writer, term string) {
	if len(args) == 0 {
		fmt.Fprintln(out, "usage: run <program> [args...]")
		return
	}
	env := withEnv([]string{"PATH=/bin", "HOME=/", "TERM=" + term}, k.env)
	p, err := k.procs.Spawn(vfs.Clean(args[0]), args, env)
	if err != nil {
		fmt.Fprintf(out, "run: %s: %v\n", args[0], err)
		return
	}
	p.TakeConsole() // W59-S02: the console serves its session until it ends
	stop := make(chan []byte)
	go forwardInput(k, stop)
	status, reason := p.Wait()
	stop <- nil
	k.con.Unread(<-stop) // typed ahead, never read: back to the console
	p.LeaveConsole()
	k.tty.SetForeground(0)
	switch {
	case reason != "":
		fmt.Fprintf(out, "run: %s: killed (status %d)\n", args[0], status)
	case p.TermSig() != 0: // exit(255) is status 255 too, so ask
		fmt.Fprintf(out, "run: %s: killed by signal %d\n", args[0], p.TermSig())
	case status != 0:
		fmt.Fprintf(out, "run: %s: exit status %d\n", args[0], status)
	}
}

// forwardInput gives the terminal what the running program may see: ^C
// and friends at once, other keys only while it waits in read (one line at
// a time). On stop it answers with the keys it held back. BUG-0220: bytes
// already queued are taken together and given in one InputAll, and an
// escape sequence whose rest has not arrived waits for it, at most one
// tick (a lone ESC is then the Escape key), so a raw reader never sees a
// key's sequence cut in two.
func forwardInput(k *kernel, stop chan []byte) {
	const tailWait = 5 * time.Millisecond
	var held []byte
	var lastIn time.Time
	tick := time.NewTicker(tailWait)
	defer tick.Stop()
	for {
		select {
		case b := <-k.input:
			held, lastIn = k.takeInput(held, b), time.Now()
		case <-tick.C:
		case <-stop:
			stop <- held
			return
		}
		stale := time.Since(lastIn) >= tailWait
		for len(held) > 0 && k.tty.HasReader() {
			n := len(held)
			if i := slices.IndexFunc(held, func(c byte) bool { return c == '\r' || c == '\n' || c == 4 }); i >= 0 {
				n = i + 1 // the reader returns with this line: wait for its next read
			} else if !stale {
				n -= tty.EscapeTail(held)
			}
			if n == 0 {
				break
			}
			last := held[n-1]
			k.tty.InputAll(held[:n])
			held = held[n:]
			if last == '\r' || last == '\n' || last == 4 {
				break
			}
		}
	}
}

// takeInput adds b and every byte already queued behind it to held; a
// signal key goes to the terminal at once.
func (k *kernel) takeInput(held []byte, b byte) []byte {
	for {
		if k.tty.IsSignal(b) {
			k.tty.Input(b)
		} else {
			held = append(held, b)
		}
		select {
		case b = <-k.input:
		default:
			return held
		}
	}
}
