#!/bin/sh
# alpine-print-session.sh - the X session of make print-programs-smoke
# (W56-S08), run by burrow's ~/.xinitrc beside dwm with its output on
# /dev/tty1; root has turned printing on. The keys file
# (tests/smoke/keys/alpine-print.keys) prints from each program's own
# dialog: Burrow's gedit (GTK) and qtpad (Qt), then LibreOffice's Writer
# and zathura from the keep-id container, which sees cupsd's socket through
# /run/host. Each window prints "print: <name> up" once xfocus finds it and
# "print: <name> closed" when it ends; then CUPS must have finished its
# job, so the host's printer has the page (tests/smoke/print-programs.py).
# Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S08).
A=/opt/pod/bin/burrow-apk
X=/opt/x11/bin/xfocus
LP=/opt/emu/bin
say() { echo "print: $*"; }
show() { tail -8 "$1" | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g'; }
jobs_done=0

# window NAME CLASS command...: start it, say when its window is there, wait
# for it to end (the keys close it) and for its job to leave the queue
window() {
	name=$1 class=$2
	shift 2
	"$@" > ~/"$name".log 2>&1 &
	pid=$!
	if $X -w -t 300 "$class" > ~/"$name".xfocus 2>&1; then
		say "$name up"
	else
		say "$name: no window"
		cat ~/"$name".xfocus
		show ~/"$name".log
		kill $pid 2> /dev/null
	fi
	wait $pid
	grep "printed to\|could not print" ~/"$name".log # qtpad says so itself
	say "$name closed"
	jobs_done=$((jobs_done + 1))
	i=0
	while [ $i -lt 90 ]; do
		[ "$($LP/lpstat -W completed -o | wc -l)" -ge $jobs_done ] && { say "$name printed"; return; }
		sleep 1
		i=$((i + 1))
	done
	say "$name: no finished job"
	$LP/lpstat -t
	show ~/"$name".log
}

i=0
while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
window gedit gedit gedit ~/blocks.txt
window qtpad qtpad qtpad ~/ratio.txt
$A create > ~/create.log 2>&1 && say created || { say create failed; show ~/create.log; }
$A add libreoffice-writer font-liberation font-dejavu dbus zathura zathura-pdf-mupdf > ~/add.log 2>&1
say added $?
# the first start makes the profile, which is then told to show no tip
$A run soffice --headless --convert-to txt:Text --outdir /tmp ~/letter.docx > ~/first.log 2>&1
XCU=~/.config/libreoffice/4/user/registrymodifications.xcu
[ -f $XCU ] && sed -i 's|</oor:items>|<item oor:path="/org.openoffice.Office.Common/Misc"><prop oor:name="ShowTipOfTheDay" oor:op="fuse"><value>false</value></prop></item></oor:items>|' $XCU && say profile set
window writer libreoffice-writer $A run soffice --writer ~/letter.docx
window zathura org.pwmt.zathura $A run zathura ~/doc.pdf
$A rm > /dev/null 2>&1
say session done
