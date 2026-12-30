# Burrow on the network

Burrow has a network (W17): a Go driver for QEMU's Intel e1000 card, gVisor's TCP/IP stack inside the Go kernel ([ADR-0009](../03-decisions/ADR-0009-gvisor-tcpip.md)), and Linux sockets for user programs, so busybox `wget`, `ping` and `httpd`, Go's `net/http` and C programs written for Linux work unchanged. This guide is how to use it; [WORKBENCH.md](WORKBENCH.md) is the workbench underneath and [POSIX_COVERAGE.md](../02-architecture/POSIX_COVERAGE.md) lists every socket call.

## Start it

From the repository, in WSL or Linux:

```sh
make busybox ports      # once: busybox (wget, ping, httpd, nslookup, nc) and the workbench's tools
make run-net            # the workbench in a QEMU window, on QEMU's user network
```

`make run-net` is `make run-dev` with the network spelled out and the host's port 8080 forwarded into Burrow (`RUN_NET_FWD=9090 make run-net` picks another host port). Every Burrow image has the card, though: QEMU gives each machine an e1000 on its user network unless told otherwise, so `make run-go` and the others are on the network too, just without a forwarded port.

## Addresses

QEMU's user network is a private, fixed one, and Burrow's addresses come from `/etc/net.conf` on the initrd, until the root disk's own file says otherwise ("A fixed address" below):

| Address | What it is |
|---|---|
| 10.0.2.15/24 | Burrow (`eth0`), and `burrow` in `/etc/hosts` |
| 10.0.2.2 | the gateway, which is also the host: a server on the host's 127.0.0.1 answers here; `host` in `/etc/hosts` |
| 10.0.2.3 | DNS: QEMU forwards each query to the host's resolver (`/etc/resolv.conf`) |
| 127.0.0.1, ::1 | loopback inside Burrow |

IPv6 works on loopback and between programs inside Burrow; `eth0` is configured for IPv4 only. There is no DHCP: the addresses never change. At boot the kernel asks for the gateway by ARP and pings it (`[e1000] INFO: 10.0.2.2 is at ...`, `[net] INFO: 10.0.2.2 answers ping in N ms`); the console command `net` shows the interfaces, addresses, routes and counters.

## Reaching the host and the internet

```text
run /bin/busybox sh
wget -O - http://host:8000/              a server on the host (python3 -m http.server 8000 there)
ping -c 3 10.0.2.2                       the gateway answers (pings beyond it depend on the host)
nslookup example.com                     names through QEMU's DNS
/bin/gofetch https://example.com/        HTTPS with Go's crypto, checked against Mozilla's roots
```

The internet is reachable when the host is: QEMU relays Burrow's TCP and UDP connections through the host's own sockets. `gofetch` (`user/go/gofetch`) carries its certificate roots inside the binary (`golang.org/x/crypto/x509roots/fallback`), because Burrow has no CA store; `-k` skips the check, `-o file` saves the body, `-stats` reports the rate. busybox `wget` speaks HTTP only (no TLS for C programs yet).

## Serving from Burrow

A server inside Burrow is reached from the host through the forwarded port:

```text
httpd -f -p 8080 -h /home                busybox httpd serves your home disk
/bin/goserve -addr :8080 -dir /home      or Go's net/http does
```

then open `http://localhost:8080/` on the host. Only forwarded ports are reachable from outside: QEMU's user network does not route to Burrow otherwise. A server can be stopped and started again on the same port at once (`SO_REUSEADDR`, which busybox httpd and Go set).

## What is supported

- **Sockets:** `AF_INET` and `AF_INET6`, TCP (`SOCK_STREAM`) and UDP (`SOCK_DGRAM`), raw ICMP for `ping`; blocking and non-blocking, `poll`, `select` and epoll; `connect` with `EINPROGRESS` and `SO_ERROR`; the common options (`SO_REUSEADDR`, `SO_KEEPALIVE`, the buffer sizes, `TCP_NODELAY`, the keepalive timers, `IPV6_V6ONLY`). Errors are Linux's numbers.
- **Names:** `/etc/hosts`, `/etc/resolv.conf`, `/etc/services`, `/etc/protocols`; musl and Go read them as on Linux. `sethostname` changes what `uname -n` says.
- **Speed** (QEMU without KVM; `make net-bench`): about 5.5 MB/s for a 10 MB download from the host, and a dozen short connections a second to busybox httpd, which forks for each; loopback TCP moves about 35 MB/s between two processes.
- **Not yet:** packet sockets and raw sockets beyond ICMP, `SIOC*` interface ioctls (so no `ifconfig`; use the console's `net`), a firewall. (DHCP and virtio-net came in W23, TLS for C programs in W24: the sections below.)

## How it is tested

`make net-smoke` (in `make test`) needs nothing beyond the host: Burrow's busybox and `gofetch` fetch from Python servers on the host (plain HTTP and TLS with a throwaway certificate), `ping` the gateway, and the host fetches from busybox httpd and `goserve` inside Burrow through forwarded ports (`tests/smoke/net-smoke.sh`, `net-serve.sh`, `fetch.py`). `make ports-smoke` runs `user/nettest`, the socket checks, on the host's Linux first and then on Burrow; `make net-bench` checks the speed against budgets. The internet is only ever needed by hand, in `make run-net`.

## virtio-net and DHCP (W23-S05)

Burrow also drives QEMU's virtio-net card (`drivers/virtionet`), and since W23-S07 the run targets (`run-net` included) attach it by default; `NIC=e1000` brings the e1000 back, and `eth0` is the same to everything above the driver. It is the faster card under QEMU: `make net-bench` downloads 10 MB at about 12 MB/s on virtio-net against 5 on the e1000.

The same driver drives the Intel 82574L (W28-S01), QEMU's `e1000e` and the card QEMU's `q35` machine has when no `-nic` says otherwise (`NIC=e1000e` on the run targets picks it on `pc`): it interrupts by MSI and logs `[e1000] INFO: eth0: 82574L, ...`. Every card the kernel finds gets the lowest free name, e1000-family cards first in PCI order, then virtio-net, so `eth0` stays the first card whatever is added after it.

Addresses can come from DHCP: put `eth0 dhcp` in `/etc/net.conf` (on the root, or in `initrd/etc/net.conf` before `make`; any `address`, `gateway` and `dns` lines stay as the fallback), or boot with the kargs word `net=dhcp` (`build/go-dev-dhcp.img` has it). The kernel asks before the stack starts, logs `[net] INFO: eth0 dhcp 10.0.2.15/24 via 10.0.2.2, lease 24h0m0s from 10.0.2.2`, renews the lease halfway through over UDP, and `net` on the console shows it. Without an answer in about 8 s it uses the fixed addresses. QEMU's user network always gives 10.0.2.15, so on it DHCP changes nothing but the source of the numbers; `/etc/resolv.conf` is rewritten from the lease only when `/etc` is writable (an ext2 root).

## A fixed address (W59-S03)

The network starts before the disks are found, with the initrd's `/etc/net.conf`. Once the root is mounted the kernel reads the root's (`kernel/cmd/kernel/netroot.go`), before any program runs, and the cards it names join again with its settings:

```text
address 192.168.1.20/24
gateway 192.168.1.1
dns     192.168.1.1
```

Then restart. The file wins over the image's `net=dhcp`; its `dns` lines go into `/etc/resolv.conf` at each start. A new root's file has only comments and changes nothing. Roots made before W59 carry the initrd's lines: a file with the same settings as the initrd's is passed over, so none of them changes its address by itself. The log says `[net] INFO: the root's /etc/net.conf`, or which line is wrong. `make netconf-smoke` boots three times to check it; `net.conf(5)` has every setting.

## Tethering a phone (W42)

A USB network card is any of three framings, all served by `kernel/usb`'s `usbnet` card: CDC-ECM (one frame a transfer), RNDIS (Microsoft's, Android's default) and CDC-NCM (blocks of frames). `usb.Choose` picks a device's configuration as Linux does (kargs `usbnet=rndis` prefers RNDIS, for QEMU's usb-net, which offers both). Each card is the lowest free `ethN`, joins the running stack when it comes and leaves when it is pulled, and asks for a lease by DHCP. The default route is the wired card's while it has a link (metric 100) and a USB card's otherwise (metric 200); `/etc/resolv.conf` follows the routing card's lease, written again once an ext2 root is mounted (a stick's root is found after the card). A phone pulled out takes its routes with it: new connections get `ENETUNREACH` and one in flight ends by its own timeout, as on Linux; plugged in again it is a new card with a new lease, perhaps a new subnet.

The xHCI keeps 8 receive transfers queued and 8 sends in flight on a network card (BUG-0148), so a frame never waits for the kernel's round trip: under KVM QEMU's usb-net moves about 7 MB/s each way (`make tether-bench`, beside the e1000e's 20 and 6.5). `make usb-net-smoke` proves ECM, RNDIS, two cards and hot-plug; `make tether-demo-smoke` is M42 in QEMU: the all-programs stick with its wired card unplugged, online through usb-net in RNDIS mode behind a hub (HTTPS, git, pip, npm, ssh, the card pulled and back, the cable back). NCM has no QEMU device: a fake device proves it in host tests. A real phone: REAL_HARDWARE.md's "A phone's tethering".

## ssh, scp and HTTPS (W24)

`make net-ports` builds the NETDATA disk, mounted at `/opt/net`: `curl` with mbedTLS, Mozilla's CA bundle at `/opt/net/etc/ssl/certs/ca-certificates.crt` (`SSL_CERT_FILE` and `CURL_CA_BUNDLE` name it for every program), and dropbear's `dropbear`, `dbclient`, `dropbearkey` and `scp`. `make browser` adds NetSurf (see DESKTOP.md).

```text
curl https://host:8443/                    checks the certificate against the bundle (or --cacert FILE)
wget https://example.org/                  busybox's own TLS: it fetches, but checks no certificate
/opt/net/bin/dropbear -R                   the ssh server, host keys made at the first connection
/opt/net/bin/dbclient burrow@127.0.0.1     Burrow's ssh client (-i KEY, -y accepts a new host key)
scp -i KEY file burrow@127.0.0.1:/tmp/     Burrow's scp, which runs dbclient
```

From the host, `make run-unix` forwards port 2222 (`RUN_SSH_FWD`) to Burrow's 22: start dropbear as root, then `ssh -p 2222 burrow@localhost` and `scp -O -P 2222 file burrow@localhost:` (`-O`: dropbear has no SFTP). Host keys and logins are UNIX.md's subject.

**Speed** (QEMU TCG; `make ssh-bench`): a key login in about 1.2-1.7 s, `scp` at about 1 MB/s each way. That is not the cipher (chacha20-poly1305 and aes128-ctr are alike, and Burrow hashes 14 MB/s) nor dropbear's window: it is what each of dropbear's blocking calls costs in Burrow (RISKS.md R-09).

**Tests:** `make tls-smoke` (busybox `wget` and `curl` over TLS from the host, `curl` refusing a wrong name and an unknown CA), `make ssh-smoke` (the host's OpenSSH logs in by password and key, two interactive shells, `scp` both ways, `dbclient` over loopback), `make browser-smoke` (NetSurf over HTTP, HTTPS and loopback); the censuses `make net-census`, `ssh-census`, `browser-census`.

## WireGuard

Burrow joins a WireGuard network with the file your provider, router or server gives you (W56-S05). The programs are on the network disk (`make net-ports`): `wireguard-go` is the tunnel, `wg` shows it, and `wg-quick` brings it up and down.

```sh
su                                        # only root may
mkdir -p /etc/wireguard
cp /mnt/home.conf /etc/wireguard/         # the name of the file is the tunnel's name
chmod 600 /etc/wireguard/home.conf        # it holds your private key
wg-quick up home
wg show                                   # "latest handshake" says it works
wg-quick down home
```

No file yet? `wg genkey | tee key | wg pubkey` makes a key pair; the other end needs the public one.

`wg-quick` is Burrow's own and reads the usual file: `Address`, `MTU`, `DNS`, `Table` (`auto` or `off`), `PreUp`, `PostUp`, `PreDown`, `PostDown` (with `%i`), and everything `wg` itself knows. `down` puts the routes and `/etc/resolv.conf` back as they were, and so does an `up` that fails.

**Everything through the tunnel** (`AllowedIPs = 0.0.0.0/0, ::/0`): Burrow has one routing table and no rules, so this becomes two routes that each cover half of all addresses, plus one that keeps the way to the server outside. Three things to know:

- Machines on your own network stay reachable directly.
- There is no kill switch: if the tunnel ends, traffic goes out the usual way again.
- If you change networks while the tunnel is up (another cable, a phone), take it down and up again. A new lease may also replace the tunnel's DNS server with the network's own.

**This desktop through the tunnel:** `remote-desktop on` (REMOTE_DESKTOP.md, section 7) answers on the tunnel's address like on any other, so the far end connects to the `Address` in Burrow's file.

`SaveConfig` is not supported, and nothing starts a tunnel at boot.

**Speed:** on the test machine, with QEMU's emulated e1000 on four CPUs, 125 Mbit/s in and 40 out, where the card alone does 352 and 112. Every packet passes through a program twice; that is the price of a tunnel that is not in the kernel.
