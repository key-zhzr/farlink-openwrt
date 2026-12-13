package main

import (
	"bytes"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestMagicPacket(t *testing.T) {
	packet, err := magicPacket("02-10-20-30-40-50")
	if err != nil {
		t.Fatal(err)
	}
	want := append(bytes.Repeat([]byte{0xff}, 6), bytes.Repeat([]byte{2, 16, 32, 48, 64, 80}, 16)...)
	if !bytes.Equal(packet[:], want) {
		t.Fatalf("wrong magic packet %x", packet)
	}
	for _, bad := range []string{"", "00:00:00:00:00:00", "ff:ff:ff:ff:ff:ff", "01:00:5e:00:00:01", "02:11:22:33:44:55:66:77"} {
		if _, err := magicPacket(bad); err == nil {
			t.Errorf("accepted invalid target %q", bad)
		}
	}
}

func TestBroadcastAddresses(t *testing.T) {
	var prefixes []netip.Prefix
	for _, value := range []string{"192.168.1.1/24", "10.20.18.31/20", "192.168.1.129/25", "172.16.4.1/31", "10.0.0.1/32", "fd00::1/64"} {
		prefixes = append(prefixes, netip.MustParsePrefix(value))
	}
	want := []netip.Addr{netip.MustParseAddr("255.255.255.255"), netip.MustParseAddr("192.168.1.255"), netip.MustParseAddr("10.20.31.255")}
	if got := broadcastAddresses(prefixes); !slices.Equal(got, want) {
		t.Fatalf("got broadcasts %v, want %v", got, want)
	}
}

func TestDiscoveryMergesLANAndRejectsIncompleteNeighbors(t *testing.T) {
	n := neighbors{"br-lan", []netip.Prefix{netip.MustParsePrefix("192.168.2.1/24")}, make(map[string]host)}
	n.readLeases(strings.NewReader(`
300 02:00:00:00:00:11 192.168.2.99 OFFICE-PC *
0 02:00:00:00:00:12 192.168.2.12 * *
100 02:00:00:00:00:13 192.168.2.13 expired *
300 02:00:00:00:00:14 192.168.3.14 guest *
bad lease
`), 100)
	n.readARP(strings.NewReader(`IP address HW type Flags HW address Mask Device
192.168.2.11 0x1 0x2 02:00:00:00:00:11 * br-lan
192.168.2.14 0x1 0x0 02:00:00:00:00:14 * br-lan
192.168.2.15 0x1 0x2 02:00:00:00:00:15 * wan
192.168.2.16 0x1 0x2 00:00:00:00:00:00 * br-lan
192.168.2.1 0x1 0x2 02:00:00:00:00:01 * br-lan
`))
	n.readIPNeighbors(strings.NewReader(`
192.168.2.20 dev br-lan lladdr 02:00:00:00:00:AA REACHABLE
192.168.2.21 lladdr 02:00:00:00:00:BB STALE
192.168.2.22 dev wan lladdr 02:00:00:00:00:CC REACHABLE
192.168.2.23 lladdr 02:00:00:00:00:DD FAILED
192.168.2.24 dev br-lan INCOMPLETE
`))
	want := map[string]host{
		"02:00:00:00:00:11": {"02:00:00:00:00:11", "192.168.2.11", "OFFICE-PC"},
		"02:00:00:00:00:12": {"02:00:00:00:00:12", "192.168.2.12", ""},
		"02:00:00:00:00:aa": {"02:00:00:00:00:aa", "192.168.2.20", ""},
		"02:00:00:00:00:bb": {"02:00:00:00:00:bb", "192.168.2.21", ""},
	}
	if !reflect.DeepEqual(n.byMAC, want) {
		t.Fatalf("unexpected LAN records %v", n.byMAC)
	}
}
