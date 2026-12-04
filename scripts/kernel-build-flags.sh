# kernel-build-flags.sh - how Burrow's Go is built (W43-S04): the kernel
# (build/kernel.elf) and the Go user programs (user/go). Sourced by the
# Makefile's recipes and by tests/go/kernel-build.sh, which builds the same
# programs on Burrow, so both sides use one set of flags and a difference in
# the bytes is a difference in the toolchain's run, never in its flags.
# Must never stamp anything that differs between machines: no VCS stamps
# (-buildvcs=false; a tree copied without .git has none), no paths
# (-trimpath), no cgo.
#
# Functions (POSIX sh; $GO is the go command, go by default, split into
# words so the census can put strace in front):
#   kb_kernel <kernel-dir> <out> <release> <version>
#   kb_user   <user-go-dir> <package> <out>
# <out> may be relative to the caller's directory.
# Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S04).

KB_TEXT=0x7e0000000000   # the kernel's text, high in the lower half (MEMORY_MAP.md §2)

kb_abs() {
  case "$1" in /*) printf '%s\n' "$1" ;; *) printf '%s/%s\n' "$(pwd)" "$1" ;; esac
}

kb_env() {
  env CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 GOFLAGS=-buildvcs=false "$@"
}

kb_kernel() {
  kb_out=$(kb_abs "$2")
  (cd "$1" && kb_env ${GO:-go} build -tags burrow -trimpath \
    -ldflags="-T $KB_TEXT -s -X burrow/kernel/proc.unameRelease=$3 -X 'burrow/kernel/proc.unameVersion=$4'" \
    -o "$kb_out" ./cmd/kernel)
}

kb_user() {
  kb_out=$(kb_abs "$3")
  (cd "$1" && kb_env ${GO:-go} build -trimpath -ldflags=-s -o "$kb_out" "$2")
}
