# typed.sh - keymap-smoke's lines on the console (W56-S02): one typed on the
# German layout the boot loaded, one on the Spanish one loadkmap puts there,
# each saved and printed as bytes. Run by burrow; su asks for root's password.
show() { echo "keys: $1$(hexdump -v -e '1/1 " %02x"' "$2")"; }
echo "keys: german"
head -n1 > de.txt
show console-de de.txt
su -c 'loadkmap < /usr/share/keymaps/es.bmap'
echo "keys: spanish"
head -n1 > es.txt
show console-es es.txt
