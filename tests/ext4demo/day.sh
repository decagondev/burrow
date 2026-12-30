# day.sh - what burrow does in the M57 demo (W57-S08), sourced in a shell on
# Burrow by tests/ext4demo/demo.py from the disk at /mnt: builds Lua, is cut
# off in the second build, looks after the next boot whether all it had synced
# is there, builds again, is cut off again, and at last reads what Linux
# wrote. The marks are split so that no echo of a line is one. Changes nothing
# outside the home and /tmp.
cd ~

# sums <folder>: every file's SHA-256 goes to <folder>.sums
sums() { find $1 -type f | sort | xargs sha256sum > $1.sums; }

# build <folder>: Lua from its tarball, with Burrow's own gcc
build() {
  rm -rf $1 lua-5.4.9 && tar -xzf /mnt/lua-5.4.9.tar.gz && mv lua-5.4.9 $1 &&
    echo compi''ling $1 && make -C $1 -j$(grep -c ^processor /proc/cpuinfo) posix MYLDFLAGS=-static > /tmp/$1.log 2>&1 ||
    { tail -n 20 /tmp/$1.log; echo step 1 fai''led; }
}

# safe <word>: says it only if the sync before it reached the disk; sync(2)
# cannot tell, but a volume whose commit failed takes no change after it
safe() { sync && : > alive && echo sa''fe $1; }

whole() { sha256sum -c $1.sums > /tmp/check 2>&1 && echo who''le $1: $(grep -c ': OK$' /tmp/check) files || { grep -v ': OK$' /tmp/check | head -n 5; echo step 2 fai''led; }; }
says() { $1/src/lua -e 'print("lu" .. "a says " .. 6 * 7)'; }

morning() { build first; sums first; says first; safe first; build second; echo bui''lt second; }
noon() { whole first; says first; build second; sums second; says second; safe second; }
# the power goes in the middle of this
idle() { while build third; do :; done; }
evening() { whole first; whole second; whole from-linux; echo from-linux/late*; says second; }
