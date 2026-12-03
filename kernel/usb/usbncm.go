// usbncm.go is CDC-NCM as a network card (W42-S04): a communications
// interface 02.0D.00 with the union, Ethernet and NCM functional
// descriptors, its data interface left at setting 0 while the device is
// asked its NTB parameters, told the largest block it may send
// (SET_NTB_INPUT_SIZE, eight bytes when the NCM descriptor says so) and,
// when it also speaks NTB32, to use NTB16; then the data setting with two
// bulk endpoints, frames gathered into NTB16 blocks (package ncm) on the
// usbnet card and the link from CDC's notifications as ECM's. Blocks are
// at most one page each way: the xHCI moves no more in one transfer.
// NCM 1.0 §5.2.1, §6.2, §7.2. Docs:
// docs/04-plan/waves/WAVE-42-usb-tethering.md (S04).
package usb

import (
	"encoding/binary"
	"fmt"

	"burrow/kernel/driver"
	"burrow/kernel/usb/ncm"
)

// NCM's descriptor and requests (NCM 1.0 §5.2.1, table 6-2).
const (
	cdcNCM              = 0x1A
	reqGetNTBParameters = 0x80
	reqSetNTBFormat     = 0x84
	reqSetNTBInputSize  = 0x86
	ncmCapFilter        = 1 << 0
	ncmCapInputSize8    = 1 << 5
	ncmBlockBytes       = 4096 // a block's largest each way: the xHCI's one page
	ncmFormatNTB16Value = 0
)

// ncmFraming packs frames into NTB16 blocks and takes them apart.
type ncmFraming struct {
	p         ncm.Params
	inBytes   int
	outBytes  int
	outPacket int
	seq       uint16 // only the card's sender touches it
}

func (f *ncmFraming) rxBytes() int { return f.inBytes }

func (f *ncmFraming) unwrap(b []byte, each func([]byte)) error { return ncm.Split(b, each) }

func (f *ncmFraming) wrap(frame []byte) []byte {
	b, _ := f.gather([][]byte{frame})
	return b
}

func (f *ncmFraming) gather(q [][]byte) ([]byte, int) {
	blk := ncm.NewBlock(f.p, f.outBytes)
	took := 0
	for took < len(q) && blk.Add(q[took]) {
		took++
	}
	if took == 0 {
		return nil, 1
	}
	f.seq++
	return blk.Bytes(f.seq, f.outPacket), took
}

// ncmSetup asks the device its parameters and sets its input size and
// format, with the data interface at setting 0.
func ncmSetup(d Device, ctl Interface) (ncm.Params, int, error) {
	idx := uint16(ctl.Number)
	b := make([]byte, ncm.ParamsBytes)
	n, err := d.Control(Setup{RequestType: DirIn | TypeClass | RecipInterface, Request: reqGetNTBParameters,
		Index: idx, Length: uint16(len(b))}, b)
	if err != nil {
		return ncm.Params{}, 0, fmt.Errorf("NTB parameters: %w", err)
	}
	p, err := ncm.ParseParams(b[:n])
	if err != nil {
		return ncm.Params{}, 0, err
	}
	var caps byte
	if x, ok := functional(ctl, cdcNCM); ok && len(x) >= 5 { // [0x24, 0x1A, bcdNcmVersion, bmNetworkCapabilities]
		caps = x[4]
	}
	in := min(int(p.InMaxBytes), ncmBlockBytes)
	size := binary.LittleEndian.AppendUint32(nil, uint32(in))
	if caps&ncmCapInputSize8 != 0 {
		size = append(size, 0, 0, 0, 0) // wNtbInMaxDatagrams 0: no limit
	}
	if _, err := d.Control(Setup{RequestType: TypeClass | RecipInterface, Request: reqSetNTBInputSize,
		Index: idx, Length: uint16(len(size))}, size); err != nil {
		return ncm.Params{}, 0, fmt.Errorf("input size: %w", err)
	}
	if p.Formats&ncm.FormatNTB32 != 0 {
		if _, err := d.Control(Setup{RequestType: TypeClass | RecipInterface, Request: reqSetNTBFormat,
			Value: ncmFormatNTB16Value, Index: idx}, nil); err != nil {
			return ncm.Params{}, 0, fmt.Errorf("NTB16: %w", err)
		}
	}
	if caps&ncmCapFilter != 0 { // a device may still stall it, as ECM's
		d.Control(Setup{RequestType: TypeClass | RecipInterface, Request: reqSetPacketFilter,
			Value: packetFilterDirected | packetFilterBcast | packetFilterAllMulti, Index: idx}, nil)
	}
	return p, in, nil
}

// openNCM finds the function's data interface and MAC, sets the device
// up and starts the card.
func openNCM(d Device, cfg Config, ctl Interface, warn func(string, ...any)) (*Card, error) {
	u, ok := functional(ctl, cdcUnion)
	if !ok || len(u) < 4 {
		return nil, fmt.Errorf("no union descriptor")
	}
	data, ok := cfg.Interface(u[3])
	if !ok {
		return nil, fmt.Errorf("no data interface %d", u[3])
	}
	setting, in, out, ok := dataSetting(data)
	if !ok || setting.AltSetting == 0 {
		return nil, fmt.Errorf("data interface %d: no setting with bulk IN and OUT", data.Number)
	}
	e, ok := functional(ctl, cdcEthernet)
	if !ok || len(e) < 9 {
		return nil, fmt.Errorf("no Ethernet descriptor")
	}
	mac, ok := parseMAC(ReadString(d, e[2]))
	if !ok {
		return nil, fmt.Errorf("no MAC in string %d", e[2])
	}
	if err := SetInterface(d, data.Number, 0); err != nil { // NCM 1.0 §7.2: set up with no data moving
		return nil, fmt.Errorf("data interface %d setting 0: %w", data.Number, err)
	}
	p, inBytes, err := ncmSetup(d, ctl)
	if err != nil {
		return nil, err
	}
	f := &ncmFraming{p: p, inBytes: inBytes, outBytes: min(int(p.OutMaxBytes), ncmBlockBytes), outPacket: int(out.MaxPacket)}
	mtu := ethMTU
	if seg := int(binary.LittleEndian.Uint16(e[7:])); seg > ethHeaderBytes+64 {
		mtu = min(seg-ethHeaderBytes, ethMTU)
	}
	for mtu > rndisMinMTU && !ncm.Fits(p, f.outBytes, ethHeaderBytes+mtu) {
		mtu--
	}
	if err := SetInterface(d, data.Number, setting.AltSetting); err != nil {
		return nil, fmt.Errorf("data interface %d setting %d: %w", data.Number, setting.AltSetting, err)
	}
	var notify *Endpoint
	if ep, ok := interruptIn(ctl); ok {
		notify = &ep
	}
	return newCard("cdc-ncm", d, f, in, out, notify, mac, mtu, warn)
}

// startNCM opens the card and registers it.
func startNCM(env *driver.Env, d Device, cfg Config, ctl Interface) (string, error) {
	c, err := openNCM(d, cfg, ctl, env.Log.Warnf)
	if err != nil {
		return "", err
	}
	name := register(env, c)
	env.Log.Infof("%s: cdc-ncm, MAC %v, MTU %d", name, c.MAC(), c.MTU())
	return " " + name, nil
}
