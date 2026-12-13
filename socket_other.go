//go:build !linux

package main

import (
	"errors"
	"net"
	"syscall"
)

var errPlatform = errors.New("LAN-bound Wake-on-LAN requires Linux or OpenWrt")

func broadcastControl(string) func(string, string, syscall.RawConn) error {
	return func(string, string, syscall.RawConn) error { return errPlatform }
}

func sendEthernet(*net.Interface, []byte) error { return errPlatform }
