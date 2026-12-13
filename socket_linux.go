package main

import (
	"encoding/binary"
	"errors"
	"net"
	"syscall"
)

// Keep even 255.255.255.255 on the configured LAN bridge, regardless of the
// router's default (WAN) route.
func broadcastControl(name string) func(string, string, syscall.RawConn) error {
	return func(_, _ string, c syscall.RawConn) error {
		var sockErr error
		err := c.Control(func(fd uintptr) {
			sockErr = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, name)
			if sockErr == nil {
				sockErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1)
			}
		})
		return errors.Join(err, sockErr)
	}
}

func sendEthernet(iface *net.Interface, packet []byte) error {
	if len(iface.HardwareAddr) != 6 {
		return errors.New("LAN interface has no Ethernet address")
	}
	var frame [14 + magicSize]byte
	for i := range 6 {
		frame[i] = 0xff
	}
	copy(frame[6:12], iface.HardwareAddr)
	binary.BigEndian.PutUint16(frame[12:14], 0x0842)
	copy(frame[14:], packet)
	proto := binary.NativeEndian.Uint16(frame[12:14])
	fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, int(proto))
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	dst := &syscall.SockaddrLinklayer{Protocol: proto, Ifindex: iface.Index, Halen: 6}
	copy(dst.Addr[:], frame[:6])
	return syscall.Sendto(fd, frame[:], syscall.MSG_DONTWAIT, dst)
}
