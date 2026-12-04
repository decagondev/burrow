// modtest - W43-S03: a module whose three dependencies come from a module
// proxy (tests/smoke/go-proxy.py on the host, the tree make go-modules
// pinned): go-cmp's Diff, uuid's name-based UUID and x/sync's errgroup.
// Prints the same lines wherever it runs; never reads the network itself.
// Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md.
package main

import (
	"fmt"
	"strings"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

func main() {
	fmt.Println("modtest: uuid", uuid.NewSHA1(uuid.NameSpaceDNS, []byte("burrow")))
	diff := cmp.Diff([]string{"go", "on", "linux"}, []string{"go", "on", "burrow"})
	fmt.Println("modtest: cmp sees", strings.Count(diff, "\n-")+strings.Count(diff, "\n+"), "changed lines")
	var g errgroup.Group
	sums := make([]int, 4)
	for i := range sums {
		g.Go(func() error {
			for n := 1; n <= 1000*(i+1); n++ {
				sums[i] += n
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		fmt.Println("modtest: errgroup failed:", err)
		return
	}
	fmt.Println("modtest: errgroup sums", sums)
}
