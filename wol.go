package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const magicSize = 6 + 16*6

func ethernetMAC(value string) (net.HardwareAddr, error) {
	mac, err := net.ParseMAC(strings.TrimSpace(value))
	if err != nil || len(mac) != 6 || mac[0]&1 != 0 || [6]byte(mac) == [6]byte{} {
		return nil, errors.New("enter an individual Ethernet MAC address")
	}
	return mac, nil
}

func magicPacket(value string) ([magicSize]byte, error) {
	var packet [magicSize]byte
	mac, err := ethernetMAC(value)
	if err != nil {
		return packet, err
	}
	for i := range 6 {
		packet[i] = 0xff
	}
	for i := 6; i < len(packet); i += 6 {
		copy(packet[i:], mac)
	}
	return packet, nil
}

func lanInterface(name string) (*net.Interface, []netip.Prefix, error) {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return nil, nil, err
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return nil, nil, err
	}
	var prefixes []netip.Prefix
	for _, addr := range addrs {
		if prefix, err := netip.ParsePrefix(addr.String()); err == nil && prefix.Addr().Is4() {
			prefixes = append(prefixes, prefix)
		}
	}
	return iface, prefixes, nil
}

func broadcastAddresses(prefixes []netip.Prefix) []netip.Addr {
	out := []netip.Addr{netip.AddrFrom4([4]byte{255, 255, 255, 255})}
	for _, p := range prefixes {
		if !p.Addr().Is4() || p.Bits() >= 31 {
			continue
		}
		addr := p.Addr().As4()
		mask := net.CIDRMask(p.Bits(), 32)
		for i := range addr {
			addr[i] |= ^mask[i]
		}
		broadcast := netip.AddrFrom4(addr)
		if !slices.Contains(out, broadcast) {
			out = append(out, broadcast)
		}
	}
	return out
}

// wake counts successful local sends. A sleeping NIC cannot acknowledge them.
func wake(name string, raw bool, value string) (int, error) {
	packet, err := magicPacket(value)
	if err != nil {
		return 0, err
	}
	iface, prefixes, err := lanInterface(name)
	if err != nil {
		return 0, fmt.Errorf("LAN interface %s: %w", name, err)
	}
	var sent int
	lc := net.ListenConfig{Control: broadcastControl(name)}
	conn, sendErr := lc.ListenPacket(context.Background(), "udp4", ":0")
	if sendErr == nil {
		defer conn.Close()
		_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
		for _, addr := range broadcastAddresses(prefixes) {
			for _, port := range []uint16{9, 7} {
				dst := net.UDPAddrFromAddrPort(netip.AddrPortFrom(addr, port))
				if _, err := conn.WriteTo(packet[:], dst); err == nil {
					sent++
				} else {
					sendErr = err
				}
			}
		}
	}
	if raw {
		if err := sendEthernet(iface, packet[:]); err == nil {
			sent++
		} else {
			sendErr = errors.Join(sendErr, err)
		}
	}
	if sent == 0 {
		return 0, sendErr
	}
	return sent, nil
}
