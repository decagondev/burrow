# root.sh - what ready.sh does as root (W56-S09): each step a person takes
# once on a new machine, with the commands of the guides.
PATH=$PATH:/opt/net/bin:/opt/emu/bin
stop() { echo "demo: F""AIL $*"; exit 1; }
wg-quick up home 2> /tmp/wg.log || { cat /tmp/wg.log; stop "the tunnel"; }
ping -c 1 -W 10 10.77.0.1 > /dev/null || stop "nobody at the tunnel's far end"
echo "demo: the tunnel is up"
printing on && printing add office 10.0.2.2:@PORT@ || stop printing
echo '@PASSWORD@' | remote-desktop on burrow || stop "the remote desktop"
stick=$(sed -n 's/.*\(ub[a-z][0-9]*\)$/\1/p' /proc/partitions | tail -n 1)
mount -t exfat -o uid=1000,gid=1000 "/dev/$stick" /home/burrow/stick || stop "the stick $stick"
grep -q '/home/burrow/stick exfat .*uid=1000' /proc/mounts && echo "demo: the stick is burrow's"
echo "demo: ready"
