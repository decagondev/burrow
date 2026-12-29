// Command peer is the other end of the tunnel for make wireguard-smoke
// (W56-S05): WireGuard with gVisor's network inside this process, so the
// host needs no root and gets no interface. It answers pings to its tunnel
// address and to one outside address (the "internet" behind a full tunnel),
// serves HTTP on port 80 of both, a DNS server that knows one name, and a
// stream of zeros to measure with (that one on the host's loopback too). Never forwards anything to the host's
// own network.
//
//	peer <udp-port> <address-burrow-reaches-it-at> <dir> [<tcp-port>]
//
// With a TCP port, a connection to it on the host's loopback goes through the
// tunnel to Burrow's remote desktop, 10.77.0.2:3389 (W56-S09).
//
// It makes both ends' keys afresh and writes Burrow's files into dir:
// split.conf (the tunnel's own networks) and full.conf (everything, and the
// peer's DNS).
//
// Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S05).
package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	stdnet "net"
	"net/http"
	"net/netip"
	"os"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

// What is on the tunnel's far side: the peer itself, a server on the
// "internet" and its name. Documentation addresses, so that a packet that
// strays reaches nobody.
var (
	addresses = []netip.Addr{
		netip.MustParseAddr("10.77.0.1"), netip.MustParseAddr("198.51.100.7"),
		netip.MustParseAddr("fd77::1"), netip.MustParseAddr("2001:db8::7"),
	}
	knownName = "\x06secret\x04test\x00"
	knownAddr = [4]byte{198, 51, 100, 7}
)

func main() {
	if len(os.Args) != 4 && len(os.Args) != 5 {
		log.Fatal("usage: peer <udp-port> <address-burrow-reaches-it-at> <dir> [<tcp-port>]")
	}
	port, dir := os.Args[1], os.Args[3]
	mine, theirs := newKey(), newKey()
	writeConf(dir+"/split.conf", mine, theirs, os.Args[2]+":"+port, "", "10.77.0.0/24, fd77::/64")
	writeConf(dir+"/full.conf", mine, theirs, os.Args[2]+":"+port, "DNS = 10.77.0.1, test\n", "0.0.0.0/0, ::/0")
	tun, net, err := netstack.CreateNetTUN(addresses, nil, device.DefaultMTU)
	if err != nil {
		log.Fatal(err)
	}
	dev := device.NewDevice(tun, conn.NewDefaultBind(), device.NewLogger(device.LogLevelError, "peer: "))
	err = dev.IpcSet(fmt.Sprintf("private_key=%x\nlisten_port=%s\npublic_key=%x\nallowed_ip=10.77.0.2/32\nallowed_ip=fd77::2/128\n",
		mine.Bytes(), port, theirs.PublicKey().Bytes()))
	if err == nil {
		err = dev.Up()
	}
	if err != nil {
		log.Fatal(err)
	}
	go serveDNS(net)
	if len(os.Args) == 5 {
		l, err := stdnet.Listen("tcp", "127.0.0.1:"+os.Args[4])
		if err != nil {
			log.Fatal(err)
		}
		go relay(l, net)
	}
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		log.Printf("page for %s asked at %s", r.RemoteAddr, r.Host)
		fmt.Fprintf(w, "through-the-tunnel to %s from %s\n", r.Host, r.RemoteAddr)
	})
	http.HandleFunc("/zeros", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(int64(zeroBytes)))
		io.CopyN(w, zeros{}, zeroBytes)
	})
	http.HandleFunc("/sink", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		n, _ := io.Copy(io.Discard, r.Body)
		fmt.Fprintf(w, "sunk %d bytes in %d ms\n", n, time.Since(start).Milliseconds())
	})
	l, err := net.ListenTCPAddrPort(netip.AddrPortFrom(netip.Addr{}, 80))
	if err != nil {
		log.Fatal(err)
	}
	// the same speed measured without the tunnel: Burrow reaches the host's
	// loopback at 10.0.2.2
	go func() { log.Fatal(http.ListenAndServe("127.0.0.1:"+port, nil)) }()
	log.Print("listening")
	log.Fatal(http.Serve(l, nil))
}

// desktop is Burrow's RDP server inside the tunnel.
var desktop = netip.MustParseAddrPort("10.77.0.2:3389")

// relay carries each connection to l through the tunnel to the desktop.
func relay(l stdnet.Listener, net *netstack.Net) {
	for {
		a, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer a.Close()
			b, err := net.DialTCPAddrPort(desktop)
			if err != nil {
				log.Printf("no desktop in the tunnel: %v", err)
				return
			}
			defer b.Close()
			log.Printf("the desktop at %s through the tunnel", desktop)
			go func() { io.Copy(b, a); b.CloseWrite() }()
			io.Copy(a, b)
		}()
	}
}

func newKey() *ecdh.PrivateKey {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		log.Fatal(err)
	}
	return k
}

// writeConf writes a file as a VPN provider would hand it out.
func writeConf(path string, mine, theirs *ecdh.PrivateKey, endpoint, dns, allowed string) {
	b64 := base64.StdEncoding.EncodeToString
	conf := fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = 10.77.0.2/24, fd77::2/64\nMTU = 1420\n%s\n"+
		"[Peer]\nPublicKey = %s\nAllowedIPs = %s\nEndpoint = %s\n",
		b64(theirs.Bytes()), dns, b64(mine.PublicKey().Bytes()), allowed, endpoint)
	if err := os.WriteFile(path, []byte(conf), 0o600); err != nil {
		log.Fatal(err)
	}
}

const zeroBytes = 64 << 20

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }

// serveDNS answers A questions for the one name it knows.
func serveDNS(net *netstack.Net) {
	c, err := net.ListenUDPAddrPort(netip.AddrPortFrom(addresses[0], 53))
	if err != nil {
		log.Fatal(err)
	}
	b := make([]byte, 1500)
	for {
		n, from, err := c.ReadFrom(b)
		if err != nil {
			return
		}
		const header = 12
		end := header + len(knownName) + 4
		if n < end || string(b[header:header+len(knownName)]) != knownName {
			continue
		}
		a := append([]byte(nil), b[:end]...)
		copy(a[2:], []byte{0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}) // a response; one question
		if binary.BigEndian.Uint16(b[end-4:]) == 1 {
			a[7] = 1
			a = append(a, 0xC0, header, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
			a = append(a, knownAddr[:]...)
		}
		log.Print("a name asked")
		c.WriteTo(a, from)
	}
}
