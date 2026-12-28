# after.sh - what keymap-smoke's X programs saved, as bytes (W56-S02).
show() { echo "keys: $1$(hexdump -v -e '1/1 " %02x"' "$2")"; }
show st st.txt
show gedit g.txt
before=$(dumpkmap | md5sum) # busybox's loadkmap says nothing when it is refused
loadkmap < /usr/share/keymaps/us.bmap
[ "$(dumpkmap | md5sum)" = "$before" ] && echo "keys: a user's loadkmap changed nothing"
