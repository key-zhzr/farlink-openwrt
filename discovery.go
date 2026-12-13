package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

type host struct {
	MAC      string `json:"mac"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
}

type neighbors struct {
	iface    string
	prefixes []netip.Prefix
	byMAC    map[string]host
}

// Leases can include other OpenWrt networks. Only collect IPv4 on the selected
// LAN and keep DHCP names when a more recent ARP entry supplies the address.
func (n *neighbors) add(mac, ip, name string) {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Is4() || !addr.IsGlobalUnicast() {
		return
	}
	if !slices.ContainsFunc(n.prefixes, func(prefix netip.Prefix) bool {
		return prefix.Contains(addr) && addr != prefix.Addr()
	}) {
		return
	}
	hw, err := ethernetMAC(mac)
	if err != nil {
		return
	}
	mac = hw.String()
	prev, exists := n.byMAC[mac]
	if !exists && len(n.byMAC) >= 4096 {
		return
	}
	if name == "" || name == "*" || len(name) > 255 {
		name = prev.Hostname
	}
	n.byMAC[mac] = host{MAC: mac, IP: ip, Hostname: name}
}

func (n *neighbors) readLeases(r io.Reader, now int64) {
	s := bufio.NewScanner(r)
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) < 4 {
			continue
		}
		expires, err := strconv.ParseInt(f[0], 10, 64)
		if err == nil && (expires == 0 || expires > now) {
			n.add(f[1], f[2], f[3])
		}
	}
}

func (n *neighbors) readARP(r io.Reader) {
	s := bufio.NewScanner(r)
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) < 6 || f[5] != n.iface {
			continue
		}
		flags, err := strconv.ParseUint(f[2], 0, 32)
		if err == nil && flags&2 != 0 {
			n.add(f[3], f[0], "")
		}
	}
}

func (n *neighbors) readIPNeighbors(r io.Reader) {
	s := bufio.NewScanner(r)
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) < 3 || slices.Contains(f, "FAILED") || slices.Contains(f, "INCOMPLETE") {
			continue
		}
		if i := slices.Index(f, "dev"); i >= 0 && (i+1 >= len(f) || f[i+1] != n.iface) {
			continue
		}
		if i := slices.Index(f, "lladdr"); i > 0 && i+1 < len(f) {
			n.add(f[i+1], f[0], "")
		}
	}
}

func discover(name string) ([]host, error) {
	_, prefixes, err := lanInterface(name)
	if err != nil {
		return nil, err
	}
	n := neighbors{name, prefixes, make(map[string]host)}
	if f, err := os.Open("/tmp/dhcp.leases"); err == nil {
		n.readLeases(f, time.Now().Unix())
		_ = f.Close()
	}
	if f, err := os.Open("/proc/net/arp"); err == nil {
		n.readARP(f)
		_ = f.Close()
	}
	// Optional on stripped-down images. Neither iproute2 nor an active scan is required.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "ip", "-4", "neigh", "show", "dev", name).Output(); err == nil {
		n.readIPNeighbors(bytes.NewReader(out))
	}
	out := make([]host, 0, len(n.byMAC))
	for _, h := range n.byMAC {
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b host) int { return strings.Compare(a.MAC, b.MAC) })
	return out, nil
}
