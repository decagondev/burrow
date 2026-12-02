# Patches to the vendored modules

`kernel/vendor` holds gVisor as `go mod vendor` writes it, plus the patches
here, which `scripts/vendor-patches.sh` applies again after every
`go mod vendor`. Each changed line in `kernel/vendor` carries a comment
starting `Burrow (W41-S07, kernel/vendor-patches)`.

- `gvisor-netavark.patch` (W41-S07): what netavark's nftables rulesets need
  of gVisor's nftables and conntrack, as Linux's `nf_tables` does it:
  sets that are no maps (a lookup tests membership), `meta mark set`,
  `ct mark` read and set (a mark on each connection), anonymous sets named
  `__set%d` given the lowest free number, and a batch's sets found by its
  `NFTA_SET_ID` (gVisor looked the id up as a handle). Tested by
  `kernel/nfnl/sets_test.go` and `make pod-smoke`'s network boot.
