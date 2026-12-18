package proc

import (
	"bufio"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestCensusQt and TestCensusX11: every system call a census saw on Linux
// (tests/regression/census-qt.txt from census-qt.sh, census-x11.txt from
// x11-linux.sh) has a handler, unless its line names the slice that will
// add one ("# W15-S02 ...", "# W16-S02 ..."). A named call that already has
// a handler is an error too: the note is stale and should go.
func TestCensusQt(t *testing.T)        { checkCensus(t, "census-qt.txt") }
func TestCensusX11(t *testing.T)       { checkCensus(t, "census-x11.txt") }
func TestCensusNet(t *testing.T)       { checkCensus(t, "census-net.txt") }       // W24-S01
func TestCensusSsh(t *testing.T)       { checkCensus(t, "census-ssh.txt") }       // W24-S02
func TestCensusBrowser(t *testing.T)   { checkCensus(t, "census-browser.txt") }   // W24-S04
func TestCensusPython(t *testing.T)    { checkCensus(t, "census-python.txt") }    // W29-S01
func TestCensusGcc(t *testing.T)       { checkCensus(t, "census-gcc.txt") }       // W30-S01
func TestCensusNode(t *testing.T)      { checkCensus(t, "census-node.txt") }      // W31-S01
func TestCensusGtk(t *testing.T)       { checkCensus(t, "census-gtk.txt") }       // W32-S02
func TestCensusGit(t *testing.T)       { checkCensus(t, "census-git.txt") }       // W34-S01
func TestCensusNvim(t *testing.T)      { checkCensus(t, "census-nvim.txt") }      // W34-S03
func TestCensusTmux(t *testing.T)      { checkCensus(t, "census-tmux.txt") }      // W34-S06
func TestCensusStrace(t *testing.T)    { checkCensus(t, "census-strace.txt") }    // W35-S04
func TestCensusGdb(t *testing.T)       { checkCensus(t, "census-gdb.txt") }       // W35-S05
func TestCensusSdl(t *testing.T)       { checkCensus(t, "census-sdl.txt") }       // W40-S01
func TestCensusPod(t *testing.T)       { checkCensus(t, "census-pod.txt") }       // W41-S01
func TestCensusUtilLinux(t *testing.T) { checkCensus(t, "census-utillinux.txt") } // W42-S06
func TestCensusGoTools(t *testing.T)   { checkCensus(t, "census-go-tools.txt") }  // W43-S01
func TestCensusBtop(t *testing.T)      { checkCensus(t, "census-btop.txt") }      // W51-S04
func TestCensusJava(t *testing.T)      { checkCensus(t, "census-java.txt") }      // W44-S02
func TestCensusDotnet(t *testing.T)    { checkCensus(t, "census-dotnet.txt") }    // W44-S02
func TestCensusRust(t *testing.T)      { checkCensus(t, "census-rust.txt") }      // W44-S02
func TestCensusPwsh(t *testing.T)      { checkCensus(t, "census-pwsh.txt") }      // W48-S07
func TestCensusAvalonia(t *testing.T)  { checkCensus(t, "census-avalonia.txt") }  // W48-S08
func TestCensusBash(t *testing.T)      { checkCensus(t, "census-bash.txt") }      // W46-S01
func TestCensusGnu(t *testing.T)       { checkCensus(t, "census-gnu.txt") }       // W46-S03
func TestCensusRdp(t *testing.T)       { checkCensus(t, "census-rdp.txt") }       // W49-S01
func TestCensusAlpine(t *testing.T)    { checkCensus(t, "census-alpine.txt") }    // W52-S01

// laterSlice is a note naming the slice that adds a call ("later W41-S05"),
// or since W44-S02 the wave ("later W46": the runtimes' ports); a slice
// named alone is where the call was first seen.
var laterSlice = regexp.MustCompile(`later W\d+(-S\d+)?`)

func checkCensus(t *testing.T, file string) {
	f, err := os.Open("../../tests/regression/" + file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for line := 1; sc.Scan(); line++ {
		text, note, _ := strings.Cut(sc.Text(), "#")
		fields := strings.Fields(text)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 2 {
			t.Errorf("line %d: want \"name number\", got %q", line, sc.Text())
			continue
		}
		nr, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			t.Errorf("line %d: %v", line, err)
			continue
		}
		_, inTable := table[nr]
		_, inTTable := ttable[nr]
		served := inTable || inTTable
		later := strings.Contains(note, "W1") || laterSlice.MatchString(note) // since W41: "later W41-S05"
		switch {
		case !served && !later:
			t.Errorf("%s (%d): the census saw it and nothing serves it; implement it or name the slice", fields[0], nr)
		case served && later:
			t.Errorf("%s (%d): served now; drop the %q note", fields[0], nr, strings.TrimSpace(note))
		}
	}
}
