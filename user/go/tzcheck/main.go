// Command tzcheck prints each Unix time it is given in Go's local time
// (W50-S01, make time-smoke), as "tz: <secs> <date> <time> <zone> <offset>",
// so the smoke can hold Go's reading of /etc/localtime (or $TZ) beside
// musl's date. Go reads the zone files itself, never through libc.
// Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S01).
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

func main() {
	for _, a := range os.Args[1:] {
		n, err := strconv.ParseInt(a, 10, 64)
		if err != nil {
			fmt.Fprintln(os.Stderr, "tzcheck:", err)
			os.Exit(2)
		}
		fmt.Println("tz:", a, time.Unix(n, 0).Format("2006-01-02 15:04:05 MST -0700"))
	}
}
