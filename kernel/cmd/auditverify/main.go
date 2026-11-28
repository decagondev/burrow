// Command auditverify checks Burrow's stored audit log (W37-S04) with
// kernel/audit's own chain code: every line's mac, every prev, every
// log-start's tie to the line before it, and the key moving forward. It
// is a static Linux program, so the same binary runs on the host and on
// Burrow (the Makefile builds build/auditverify).
//
//	auditverify -genkey priv pub     a verifier key pair: pub (64 hex
//	                                 digits) is /etc/audit/verifier.pub
//	auditverify [-key priv] FILE...  the log, the files in any order:
//	                                 audit.log.N first, audit.log last
//
// Prints "auditverify: ok: ..." and exits 0, or names the first bad
// record ("audit.log:12: seq 345: its mac does not match: ...") and exits
// 1. Never changes a file. Docs: docs/04-plan/waves/WAVE-37-audit.md.
package main

import (
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"burrow/kernel/audit"
)

func main() {
	genkey := flag.Bool("genkey", false, "write a key pair: -genkey PRIV PUB")
	keyFile := flag.String("key", "", "the verifier's private key file (hex)")
	flag.Parse()
	if *genkey {
		if flag.NArg() != 2 {
			die("usage: auditverify -genkey PRIV PUB")
		}
		priv, pub, err := audit.NewVerifierKey()
		check(err)
		check(os.WriteFile(flag.Arg(0), []byte(hex.EncodeToString(priv)+"\n"), 0o600))
		check(os.WriteFile(flag.Arg(1), []byte(hex.EncodeToString(pub)+"\n"), 0o644))
		return
	}
	if flag.NArg() == 0 {
		die("usage: auditverify [-key PRIV] audit.log...")
	}
	var priv []byte
	if *keyFile != "" {
		b, err := os.ReadFile(*keyFile)
		check(err)
		priv, err = hex.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(priv) != 32 {
			die("%s: not 64 hex digits", *keyFile)
		}
	}
	names := append([]string(nil), flag.Args()...)
	sort.SliceStable(names, func(i, j int) bool { return age(names[i]) > age(names[j]) })
	var files []audit.File
	for _, n := range names {
		f, err := os.Open(n)
		check(err)
		defer f.Close()
		files = append(files, audit.File{Name: filepath.Base(n), R: f})
	}
	res, err := audit.Verify(files, priv)
	if err != nil {
		fmt.Printf("auditverify: %v\n", err)
		os.Exit(1)
	}
	seal := "sealed"
	if !res.Sealed {
		seal = "UNSEALED (the key was in the clear: damage is caught, a rewrite is not)"
	}
	torn := ""
	if res.Torn {
		torn = "; the last line is torn (a write that did not finish: a full disk, or the power)"
	}
	fmt.Printf("auditverify: ok: %d lines, %d chains, %s%s\n", res.Lines, res.Chains, seal, torn)
}

// age is how many rotations old a file is: audit.log.N is N, audit.log 0.
func age(name string) int {
	if i := strings.LastIndex(name, ".log."); i >= 0 {
		if n, err := strconv.Atoi(name[i+5:]); err == nil {
			return n
		}
	}
	return 0
}

func check(err error) {
	if err != nil {
		die("%v", err)
	}
}

func die(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "auditverify: "+f+"\n", a...)
	os.Exit(2)
}
