package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

var version = "dev"

type daemon struct {
	ctx        context.Context
	path       string
	server     string
	iface      string
	name       string
	csrf       string
	wake       func(string) (int, error)
	bindingMu  sync.Mutex // serialize pairing and forgetting, including file writes
	cancel     context.CancelFunc
	mu         sync.RWMutex
	binding    binding
	online     bool
	status     string
	hosts      []host
	discovery  string
}

func (d *daemon) scan() {
	hosts, err := discover(d.iface)
	d.mu.Lock()
	defer d.mu.Unlock()
	if err != nil {
		d.discovery = err.Error()
		return
	}
	d.hosts = hosts
	d.discovery = ""
}

// The snapshot is immutable after publication. The local page and sync client
// can share it without holding the mutex while encoding it.
func (d *daemon) snapshot() []host {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.hosts
}

func (d *daemon) activate(b binding) {
	if d.cancel != nil {
		d.cancel()
	}
	d.mu.Lock()
	d.binding, d.online, d.status = b, false, "Unpaired"
	if b.Token != "" {
		d.status = "Connecting"
	}
	d.mu.Unlock()
	if b.Token == "" {
		return
	}
	ctx, cancel := context.WithCancel(d.ctx)
	d.cancel = cancel
	client := routerClient{
		binding: b, hosts: d.snapshot, wake: d.wake,
		status: func(online bool, status string) {
			d.mu.Lock()
			defer d.mu.Unlock()
			if ctx.Err() == nil {
				d.online, d.status = online, status
			}
		},
	}
	go client.run(ctx, time.Second)
}

func (d *daemon) pair(ctx context.Context, server, credential string) error {
	d.bindingMu.Lock()
	defer d.bindingMu.Unlock()
	if d.binding.Token != "" {
		return errors.New("forget the existing binding before pairing again")
	}
	var lanMAC string
	if iface, err := net.InterfaceByName(d.iface); err == nil && len(iface.HardwareAddr) == 6 {
		lanMAC = iface.HardwareAddr.String()
	}
	b, err := register(ctx, server, d.binding.Identity, d.name, lanMAC, credential)
	if err != nil {
		return err
	}
	if err := b.save(d.path); err != nil {
		return fmt.Errorf("saving router state: %w", err)
	}
	d.activate(b)
	return nil
}

func (d *daemon) forget() error {
	d.bindingMu.Lock()
	defer d.bindingMu.Unlock()
	b := binding{Identity: d.binding.Identity}
	if err := b.save(d.path); err != nil {
		return err
	}
	d.activate(b)
	return nil
}

func main() {
	hostname, _ := os.Hostname()
	d := &daemon{}
	flag.StringVar(&d.path, "state", "/etc/farlink-router/binding.json", "private persistent state file")
	flag.StringVar(&d.iface, "iface", "br-lan", "LAN bridge interface")
	flag.StringVar(&d.name, "name", hostname, "router display name")
	flag.StringVar(&d.server, "server", "", "default HTTPS Farlink server address for setup")
	listen := flag.String("listen", "127.0.0.1:9098", "loopback web address")
	raw := flag.Bool("raw", true, "also send a raw Ethernet frame")
	showIdentity := flag.Bool("identity", false, "create or print this router's local identity and exit")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	b, err := loadBinding(d.path)
	if err != nil {
		log.Fatal(err)
	}
	if *showIdentity {
		fmt.Println(b.Identity)
		return
	}
	addr, err := net.ResolveTCPAddr("tcp", *listen)
	if err != nil || !addr.IP.IsLoopback() {
		log.Fatal("-listen must be a loopback address, e.g. 127.0.0.1:9098")
	}
	listener, err := net.ListenTCP("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	if d.csrf, err = randomID(); err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	d.ctx = ctx
	d.wake = func(mac string) (int, error) { return wake(d.iface, *raw, mac) }
	d.scan()
	d.activate(b)
	web := &http.Server{Handler: d.handler(), ReadTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second,
		IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	go func() {
		log.Printf("Farlink router %s · %s · http://%s/", version, b.Identity, listener.Addr())
		if err := web.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = web.Close()
			return
		case <-ticker.C:
			d.scan()
		}
	}
}
