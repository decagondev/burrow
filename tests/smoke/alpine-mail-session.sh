#!/bin/sh
# alpine-mail-session.sh - the X session of alpine-programs-smoke's mail
# part (W53-S07), run by burrow's ~/.xinitrc beside dwm with its output on
# /dev/tty1, so the keys file (tests/smoke/keys/alpine-mail.keys) only
# waits, takes screendumps and types. Makes the keep-id container once the
# X socket exists and installs neomutt, msmtp, newsboat, calcurse and
# Thunderbird from the host's mirror. calcurse imports ~/event.ics and
# lists the day it is on. newsboat fetches the host's feed, and its titles
# must be in its cache. neomutt in st shows a Maildir of three mails, two
# of them on a coloured line; the keys answer the first, "the editor" is
# ~/reply.sh, and msmtp hands the reply to the host's mail-sink.py (the
# host checks it: alpine-mail-host.sh). newsboat in st lists the items.
# Thunderbird, with a profile written here (one local account, no start
# page), shows its local Inbox and, by the keys, Bob's red message, and none of its processes may crash. Never
# installs anything outside the container.
# Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S07).
A=/opt/pod/bin/burrow-apk
X=/opt/x11/bin/xfocus
ST="/opt/x11/bin/st -f monospace:pixelsize=14"
say() { echo "alpine: $*"; }
show() { tail -5 "$1" | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g'; }
i=0
while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
$A create > ~/create.log 2>&1 && say created || { say create failed; show ~/create.log; }
$A add neomutt msmtp newsboat calcurse thunderbird font-dejavu dbus > ~/add.log 2>&1
say added $?
tail -2 ~/add.log
# BUG-0270: an add that fails in part still leaves Thunderbird its W^X
# setting (without it every content process crashes)
in_c() { /opt/pod/bin/podman exec -u 0 alpine sh -c "$1"; }
WX='/usr/lib/thunderbird*/defaults/pref/burrow-wx.js'
in_c "rm $WX"
$A add burrow-no-such-package > ~/noadd.log 2>&1 && say "a missing package was added: FAIL"
in_c "grep -q write_protect_code $WX" && say "setting there after a failed add" || say "no W^X setting after a failed add: FAIL"

# window NAME CLASS command...: start it, wait for its window (CLASS), say
# so, and wait for it to end (the keys close it)
window() {
	name=$1 class=$2
	shift 2
	"$@" > ~/"$name".log 2>&1 &
	pid=$!
	if $X -w -t 300 "$class" > ~/"$name".xfocus 2>&1; then
		say "$name up"
	else
		cat ~/"$name".xfocus
		show ~/"$name".log
		say "$name: no window: FAIL" # the keys would wait for it: stop here
		kill $pid 2> /dev/null
	fi
	wait $pid
	say "$name closed"
}

$A run calcurse -D ~/cal -i ~/event.ics > ~/calcurse.log 2>&1 || show ~/calcurse.log
$A run calcurse -D ~/cal -Q --from 12/24/2026 --days 1 > ~/calday.log 2>&1 || show ~/calday.log
sed 's/^/calcurse: /' ~/calday.log

mkdir -p ~/.newsboat
echo 'http://10.0.2.2:@PORT@/feed.xml' > ~/.newsboat/urls
printf 'highlight articlelist "reads mail" white red\nhighlight articlelist "reads the news" white blue\nconfirm-exit no\n' > ~/.newsboat/config
$A run newsboat -x reload print-unread > ~/newsboat.log 2>&1 || show ~/newsboat.log
sed 's/^/newsboat: /' ~/newsboat.log
n=0
for t in 'Burrow reads mail' 'Burrow reads the news'; do
	grep -a -q "$t" ~/.newsboat/cache.db && n=$((n + 1))
done
say "newsboat holds $n items of 2"

mkdir -p ~/Maildir/cur ~/Maildir/new ~/Maildir/tmp
for i in 1 2 3; do cp ~/mail$i.eml ~/Maildir/new/179782000$i.$i.burrow; done
printf 'account default\nhost 10.0.2.2\nport @MAILPORT@\nfrom burrow@example.org\ntls off\nauth off\nlogfile ~/msmtp.log\n' > ~/.msmtprc
chmod 600 ~/.msmtprc
printf 'echo "Thursday is fine, from Burrow." | cat - "$1" > "$1.new" && cp "$1.new" "$1"\nrm "$1.new"\n' > ~/reply.sh
cat > ~/.neomuttrc <<'EOR'
set mbox_type=Maildir folder=~/Maildir spool_file=~/Maildir record="" postponed=~/postponed
set real_name="Burrow" from="burrow@example.org" use_from=yes hostname=example.org
set sendmail="msmtp" editor="sh ~/reply.sh" fast_reply=yes include=yes abort_unmodified=no
set sort=date move=no quit=yes confirm_append=no sleep_time=0 sendmail_wait=0
color index white red "~s Backups"
color index white blue "~s red"
color indicator black green
EOR
# BUG-0265: st answers "what are you?" (5 bytes) but not the Linux console's
# cursor code, which is no question; its answer was read as keys
cat > ~/da.sh <<'EOR'
stty -icanon -echo min 0 time 20
printf '\033[c'; a=$(dd bs=16 count=1 2> /dev/null | wc -c)
printf '\033[?0c'; b=$(dd bs=16 count=1 2> /dev/null | wc -c)
echo "$a and $b" > ~/da.txt
EOR
$ST -e sh ~/da.sh > ~/da.log 2>&1
say "st answered $(cat ~/da.txt) bytes"
window neomutt burrow-mail $ST -n burrow-mail -e $A run neomutt
[ -s ~/msmtp.log ] && grep -o 'exitcode=.*' ~/msmtp.log | sed 's/^/msmtp: /' || say msmtp wrote no log
window newsboat burrow-news $ST -n burrow-news -e $A run newsboat

# a local account alone, none of the first-run pages; the engine would ask
P=~/tb-profile
mkdir -p "$P/Mail/Local Folders"
cp ~/inbox.mbox "$P/Mail/Local Folders/Inbox"
while read -r name value; do printf 'user_pref("%s", %s);\n' "$name" "$value"; done > $P/user.js <<'EOR'
mail.accountmanager.accounts "account1"
mail.accountmanager.localfoldersserver "server1"
mail.account.account1.server "server1"
mail.server.server1.type "none"
mail.server.server1.hostname "Local Folders"
mail.server.server1.name "Local Folders"
mail.server.server1.userName "nobody"
mail.server.server1.directory-rel "[ProfD]Mail/Local Folders"
mail.provider.suppress_dialog_on_startup true
mail.shell.checkDefaultClient false
mailnews.start_page.enabled false
mailnews.start_page_override.mstone "ignore"
datareporting.policy.dataSubmissionPolicyBypassNotification true
mail.rights.version 1
app.donation.eoy.version.viewed 999
EOR
t0=$(date +%s)
window thunderbird burrow-tb $A run thunderbird --no-remote --class burrow-tb --name burrow-tb --profile $P
say "thunderbird ran $(($(date +%s) - t0)) s"
# BUG-0266: every content process died, and the window looked well
n=$(grep -c 'exited on signal' ~/thunderbird.log)
[ "$n" = 0 ] && say "thunderbird's processes all lived" || { show ~/thunderbird.log; say "$n of thunderbird's processes crashed: FAIL"; }

if grep -l 'BadAccess' ~/*.log; then say BadAccess seen; else say no BadAccess; fi
$A rm > /dev/null 2>&1
say session done
