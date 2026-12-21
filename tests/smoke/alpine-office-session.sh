#!/bin/sh
# alpine-office-session.sh - the X session of alpine-programs-smoke's office
# part (W53-S03), run by burrow's ~/.xinitrc beside dwm with its output on
# /dev/tty1, so the keys file (tests/smoke/keys/alpine-office.keys) only
# waits, takes screendumps and types into each window. Makes the keep-id
# container once the X socket exists (PIT-219) and installs the office
# group from the host's mirror. Headless first, each timed: LibreOffice
# converts ~/letter.docx to PDF (its first start, which makes the profile),
# whose text mutool reads; ~/sheet.xlsx to CSV, whose total (=B2+B3, no
# cached value) must be 42; ssconvert does the same. Then the profile is
# told to show no tip at start and save other formats without asking, and
# the windows: Writer on the letter, Calc on the sheet (the keys type
# =B4*2 into C4 and save, and the sheet converted again must hold 84), and
# Gnumeric on the sheet as the test made it. Each window prints "alpine: <name> up" once xfocus
# finds it (with its start time) and "alpine: <name> closed" when it ends.
# The files come from tests/smoke/alpine_files.py. Never installs anything
# outside the container. Docs: WAVE-53-alpine-programs.md (S03).
A=/opt/pod/bin/burrow-apk
X=/opt/x11/bin/xfocus
say() { echo "alpine: $*"; }
show() { tail -5 "$1" | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g'; }
now() { date +%s; }
i=0
while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
$A create > ~/create.log 2>&1 && say created || { say create failed; show ~/create.log; }
t0=$(now)
$A add libreoffice-writer libreoffice-calc font-liberation font-dejavu gnumeric mupdf-tools dbus > ~/add.log 2>&1
say added $?
say "office installed in $(($(now) - t0)) s, root used $(($(df -k / | awk 'NR==2 {print $3}') / 1024)) MB"

# window NAME CLASS [command...]: start the command in the container, wait
# for its window (CLASS), say so with the time it took, and wait for it to
# end (the keys close it)
window() {
	name=$1 class=$2
	shift 2
	t0=$(now)
	$A run "$@" > ~/"$name".log 2>&1 &
	pid=$!
	if $X -w -t 300 "$class" > ~/"$name".xfocus 2>&1; then
		say "$name up"
		say "$name window after $(($(now) - t0)) s"
	else
		say "$name: no window"
		cat ~/"$name".xfocus
		show ~/"$name".log
		kill $pid 2> /dev/null
	fi
	wait $pid
	say "$name closed"
}

t0=$(now)
$A run soffice --headless --convert-to pdf --outdir ~ ~/letter.docx > ~/topdf.log 2>&1 &&
	say "letter converted to pdf (first start $(($(now) - t0)) s)" || show ~/topdf.log
$A run mutool draw -q -F txt ~/letter.pdf 2> ~/pdftext.log | grep -q 'A letter from Burrow' &&
	say pdf text read || show ~/pdftext.log
t0=$(now)
$A run soffice --headless --convert-to csv --outdir ~ ~/sheet.xlsx > ~/tocsv.log 2>&1 &&
	say "sheet converted to csv ($(($(now) - t0)) s)" || show ~/tocsv.log
grep -q '^total,42' ~/sheet.csv && say libreoffice total 42 || { say "libreoffice total: $(cat ~/sheet.csv)"; }
$A run ssconvert ~/sheet.xlsx ~/gnumeric.csv > ~/ssconvert.log 2>&1
grep -q '^total,42' ~/gnumeric.csv && say ssconvert total 42 || { say "ssconvert total: $(cat ~/gnumeric.csv)"; show ~/ssconvert.log; }

# the profile the first start made: no tip of the day at a window's start,
# and Calc saves .xlsx without asking which format to keep
XCU=~/.config/libreoffice/4/user/registrymodifications.xcu
if [ -f $XCU ]; then
	sed -i 's|</oor:items>|<item oor:path="/org.openoffice.Office.Common/Misc"><prop oor:name="ShowTipOfTheDay" oor:op="fuse"><value>false</value></prop></item>\
<item oor:path="/org.openoffice.Office.Common/Save/Document"><prop oor:name="WarnAlienFormat" oor:op="fuse"><value>false</value></prop></item>\
</oor:items>|' $XCU && say profile set
else
	say "no profile at $XCU"
fi

cp ~/sheet.xlsx ~/sheet-orig.xlsx # Gnumeric's: LibreOffice's own .xlsx uses number format 42, which Gnumeric warns of
window writer libreoffice-writer soffice --writer ~/letter.docx
window calc libreoffice-calc soffice --calc ~/sheet.xlsx
rm -f ~/sheet.csv
$A run soffice --headless --convert-to csv --outdir ~ ~/sheet.xlsx > ~/tocsv2.log 2>&1
grep -q '^total,42,84' ~/sheet.csv && say calc saved 84 || { say "calc saved: $(cat ~/sheet.csv)"; show ~/tocsv2.log; }
window gnumeric gnumeric gnumeric ~/sheet-orig.xlsx

if grep -l 'BadAccess' ~/*.log; then say BadAccess seen; else say no BadAccess; fi
$A rm > /dev/null 2>&1
say session done
