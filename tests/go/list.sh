#!/bin/sh
# list.sh - the Go toolchain's list (W43-S01): the same POSIX shell script
# on the host (under strace, for the census: make go-census) and on Burrow
# (busybox ash, W43-S03), whose outputs are compared line by line. It uses
# go from PATH, works in <work-dir> with its own HOME, GOPATH and GOCACHE
# there (GOENV=off: no user settings), and prints one "go: ..." line per
# check: the version, GOROOT found from the go command's own path, a
# program run and built, a package's tests, vet passing and refusing, a
# module whose dependency is vendored, and the build information `go
# version -m` reads back; since W43-S03 two builds at once on one empty
# cache, and, when GOTEST_PROXY names a module proxy (go-proxy.py's URL on
# Burrow, file://<tree> on the host), tests/go/mod built from it twice at
# once into an empty module cache, its downloads locked with flock (W43-S02).
# Nothing else reads the network. Never writes outside <work-dir>.
#
# Usage: [GOTEST_PROXY=<url>] tests/go/list.sh <work-dir>
# Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md.
set -e
W="${1:?usage: list.sh <work-dir>}"
here="$(cd "$(dirname "$0")" && pwd)"
rm -rf "$W" && mkdir -p "$W" && cd "$W"
W="$(pwd)"
export HOME="$W/home" GOPATH="$W/home/go" GOCACHE="$W/cache" GOENV=off
export GOTOOLCHAIN=local GOPROXY=off GOFLAGS=-buildvcs=false CGO_ENABLED=0 TZ=UTC
mkdir -p "$HOME"

# The version, and GOROOT from the go command's own place.
echo "go: $(go version)"
goroot="$(go env GOROOT)"
[ "$goroot/bin/go" -ef "$(command -v go)" ] && echo "go: GOROOT is where go is"
echo "go: env $(go env GOOS GOARCH GOTOOLCHAIN GOPROXY GOFLAGS CGO_ENABLED | tr '\n' ' ')"

# A program: go run, then go build and the binary run.
mkdir hello && cd hello
cat > hello.go <<'EOF'
package main

import (
	"fmt"
	"runtime"
	"sort"
	"strings"
)

func main() {
	words := strings.Fields("toolchain the from hello")
	sort.Strings(words)
	fmt.Printf("hello: %s on %s/%s\n", strings.Join(words, " "), runtime.GOOS, runtime.GOARCH)
}
EOF
echo "go: run says $(go run hello.go)"
go build -o hello hello.go
echo "go: built says $(./hello)"
cd "$W"

# A package with tests.
mkdir calc && cd calc
go mod init example.com/calc 2>/dev/null
cat > calc.go <<'EOF'
// Package calc adds and divides.
package calc

import "errors"

// Add returns a+b.
func Add(a, b int) int { return a + b }

// Div returns a/b, or an error for a zero b.
func Div(a, b int) (int, error) {
	if b == 0 {
		return 0, errors.New("divide by zero")
	}
	return a / b, nil
}
EOF
cat > calc_test.go <<'EOF'
package calc

import "testing"

func TestAdd(t *testing.T) {
	if got := Add(2, 3); got != 5 {
		t.Fatalf("Add(2, 3) = %d", got)
	}
}

func TestDiv(t *testing.T) {
	if _, err := Div(1, 0); err == nil {
		t.Fatal("Div(1, 0) did not fail")
	}
	if got, _ := Div(9, 3); got != 3 {
		t.Fatalf("Div(9, 3) = %d", got)
	}
}

func BenchmarkAdd(b *testing.B) {
	for i := 0; i < b.N; i++ {
		Add(i, i)
	}
}
EOF
go test -count=1 -v ./... | grep -E '^--- (PASS|FAIL)' | sed 's/ (.*//; s/^/go: test /'
go test -count=1 -run=NONE -bench=Add -benchtime=100x ./... | grep -q '^BenchmarkAdd' && echo "go: benchmark ran"

# vet: quiet on calc, a printf mistake refused.
go vet ./... && echo "go: vet passes calc"
mkdir bad && cat > bad/bad.go <<'EOF'
package bad

import "fmt"

// Say prints a string with an integer's verb.
func Say() { fmt.Printf("%d\n", "seven") }
EOF
if go vet ./bad 2> vet.err; then echo "go: vet passed bad"; fi
grep -q 'wrong type string' vet.err && echo "go: vet refuses bad's Printf"
cd "$W"

# A module whose dependency is vendored: built offline (-mod=vendor).
mkdir -p app/vendor/example.com/greet && cd app
cat > go.mod <<'EOF'
module example.com/app

go 1.27

require example.com/greet v1.0.0
EOF
cat > vendor/modules.txt <<'EOF'
# example.com/greet v1.0.0
## explicit; go 1.27
example.com/greet
EOF
cat > vendor/example.com/greet/greet.go <<'EOF'
// Package greet greets.
package greet

// Hello greets name.
func Hello(name string) string { return "hello, " + name + ", from a vendored module" }
EOF
cat > main.go <<'EOF'
package main

import (
	"fmt"

	"example.com/greet"
)

func main() { fmt.Println(greet.Hello("burrow")) }
EOF
go build -o app .
echo "go: app says $(./app)"
go version -m app | awk '$1 == "path" || $1 == "mod" || $1 == "dep" {print "go: info " $1, $2, $3}
	$1 == "build" && ($2 ~ /^(-compiler|CGO_ENABLED|GOARCH|GOOS|GOAMD64)=/) {print "go: info build " $2}'
cd "$W"

# Two builds at once on one empty cache: both binaries the same bytes.
mkdir twin && cp hello/hello.go twin/ && cd twin
GOCACHE="$W/cache2" go build -o one hello.go 2> one.err & a=$!
GOCACHE="$W/cache2" go build -o two hello.go 2> two.err & b=$!
wait $a || { cat one.err; exit 1; }
wait $b || { cat two.err; exit 1; }
cmp -s one two && echo "go: two builds at once agree: $(./one)"
cd "$W"

# A module from a proxy, built twice at once into an empty module cache.
if [ -n "${GOTEST_PROXY:-}" ]; then
  cp -R "$here/mod" mod && cd mod
  export GOPROXY="$GOTEST_PROXY" GOSUMDB=off GOMODCACHE="$W/modcache"
  go build -o m1 . 2> m1.err & a=$!
  go build -o m2 . 2> m2.err & b=$!
  wait $a || { cat m1.err; exit 1; }
  wait $b || { cat m2.err; exit 1; }
  cmp -s m1 m2 && echo "go: two module builds at once agree"
  ./m1 | sed 's/^/go: mod says /'
  go mod verify | sed 's/^/go: mod /'
  go list -m all | sed 's/^/go: mod list /'
  cd "$W"
fi

echo "go: list done"
