package main

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type routerClient struct {
	binding
	hosts  func() []host
	wake   func(string) (int, error)
	status func(bool, string)
}

var errRejected = errors.New("router credential rejected. Forget this binding and pair again")

func (c routerClient) run(ctx context.Context, initialDelay time.Duration) {
	delay := initialDelay
	for ctx.Err() == nil {
		started := time.Now()
		err := c.connect(ctx)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errRejected) {
			c.status(false, errRejected.Error())
			return
		}
		if time.Since(started) > time.Minute {
			delay = initialDelay
		}
		c.status(false, "Disconnected. Reconnecting to Farlink")
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay + rand.N(delay/2 + 1)):
		}
		delay = min(2*delay, time.Minute)
	}
}

type command struct {
	Type      string `json:"type"`
	RouterID  string `json:"router_id"`
	RequestID string `json:"request_id"`
	MAC       string `json:"mac"`
	Status    string `json:"status"`
}

func (c routerClient) connect(ctx context.Context) error {
	url := "ws" + strings.TrimPrefix(c.Server, "http") + "/router/ws"
	dialer := websocket.Dialer{HandshakeTimeout: 12 * time.Second}
	conn, response, err := dialer.DialContext(ctx, url, http.Header{"Authorization": {"Bearer " + c.Token}})
	if err != nil {
		if response != nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusUnauthorized {
				return errRejected
			}
		}
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	conn.SetReadLimit(8192)
	_ = conn.SetReadDeadline(time.Now().Add(12 * time.Second))
	var hello command
	if err := conn.ReadJSON(&hello); err != nil {
		return err
	}
	if hello.Type != "router_connected" || hello.RouterID != c.RouterID {
		return errRejected
	}
	const idle = 70 * time.Second
	_ = conn.SetReadDeadline(time.Now().Add(idle))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(idle)) })
	incoming := make(chan command)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(incoming)
		for {
			var msg command
			if err := conn.ReadJSON(&msg); err != nil {
				return
			}
			select {
			case incoming <- msg:
			case <-done:
				return
			}
		}
	}()
	write := func(msg any) error {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(msg)
	}
	report := func() error {
		if hosts := c.hosts(); hosts != nil {
			return write(map[string]any{"type": "lan_hosts", "hosts": hosts})
		}
		return nil
	}
	if err := report(); err != nil {
		return err
	}
	c.status(true, "Connected")
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	sync := time.NewTicker(time.Minute)
	defer sync.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ping.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(4*time.Second)); err != nil {
				return err
			}
		case <-sync.C:
			if err := report(); err != nil {
				return err
			}
		case msg, ok := <-incoming:
			if !ok {
				return errors.New("router socket closed")
			}
			switch msg.Type {
			case "lan_hosts_ack":
				if msg.Status == "ok" {
					c.status(true, "Connected")
				} else {
					c.status(true, "Connected. LAN report rejected")
				}
			case "wol_request":
				if msg.RequestID == "" || ctx.Err() != nil {
					continue
				}
				n, err := c.wake(msg.MAC)
				result := map[string]any{"type": "wol_result", "request_id": msg.RequestID, "status": "sent", "packets_sent": n}
				if err != nil {
					result["status"] = "failed"
					result["error"] = "Unable to send Wake-on-LAN"
				}
				if err := write(result); err != nil {
					return err
				}
			}
		}
	}
}
