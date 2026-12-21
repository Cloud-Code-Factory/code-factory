package relay

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
)

// proxySignature opens every PROXY protocol v2 header.
var proxySignature = []byte("\r\n\r\n\x00\r\nQUIT\n")

// WriteProxyHeader writes a PROXY protocol v2 header for a TCP connection from src to dst: what the relay puts at the
// start of each stream, naming the device.
func WriteProxyHeader(w io.Writer, src, dst netip.AddrPort) error {
	s, d := src.Addr().Unmap(), dst.Addr().Unmap()
	var fam byte
	var addrs []byte
	switch {
	case s.Is4() && d.Is4():
		fam = 0x11
		a, b := s.As4(), d.As4()
		addrs = append(a[:], b[:]...)
	default:
		fam = 0x21
		a, b := s.As16(), d.As16()
		addrs = append(a[:], b[:]...)
	}
	addrs = binary.BigEndian.AppendUint16(addrs, src.Port())
	addrs = binary.BigEndian.AppendUint16(addrs, dst.Port())
	h := append(append([]byte{}, proxySignature...), 0x21, fam)
	h = binary.BigEndian.AppendUint16(h, uint16(len(addrs)))
	_, err := w.Write(append(h, addrs...))
	return err
}

// ReadProxyHeader reads a PROXY protocol v2 header from r and returns the source address it names: the device's. A
// header that isn't v2's, names no address (LOCAL, or a family other than TCP over IPv4 or IPv6) is an error.
func ReadProxyHeader(r io.Reader) (netip.AddrPort, error) {
	var h [16]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return netip.AddrPort{}, fmt.Errorf("the PROXY header: %w", err)
	}
	if !bytes.Equal(h[:12], proxySignature) {
		return netip.AddrPort{}, errors.New("the stream doesn't start with a PROXY v2 header")
	}
	if h[12] != 0x21 {
		return netip.AddrPort{}, fmt.Errorf("the PROXY header's version and command are %#x, not v2 PROXY", h[12])
	}
	n := int(binary.BigEndian.Uint16(h[14:16]))
	if n > 1024 {
		return netip.AddrPort{}, fmt.Errorf("the PROXY header is %d bytes long", n)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return netip.AddrPort{}, fmt.Errorf("the PROXY header: %w", err)
	}
	var addr netip.Addr
	var port []byte
	switch h[13] {
	case 0x11:
		if n < 12 {
			return netip.AddrPort{}, errors.New("the PROXY header's IPv4 addresses are cut short")
		}
		addr, port = netip.AddrFrom4([4]byte(body[0:4])), body[8:10]
	case 0x21:
		if n < 36 {
			return netip.AddrPort{}, errors.New("the PROXY header's IPv6 addresses are cut short")
		}
		addr, port = netip.AddrFrom16([16]byte(body[0:16])), body[32:34]
	default:
		return netip.AddrPort{}, fmt.Errorf("the PROXY header names family %#x, not TCP over IPv4 or IPv6", h[13])
	}
	return netip.AddrPortFrom(addr.Unmap(), binary.BigEndian.Uint16(port)), nil
}
