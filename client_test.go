package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestReconnectSyncAndWakeResults(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	const target = "02:11:22:33:44:55"
	var connections atomic.Int32
	var sends atomic.Int32
	finished := make(chan struct{})
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "/router/ws" || r.Header.Get("Authorization") != "Bearer router-only" {
			t.Error("missing router authentication or unexpected request target")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.Close()
		_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
		if err := ws.WriteJSON(map[string]string{"type": "router_connected", "router_id": "home"}); err != nil {
			t.Error(err)
			return
		}
		var report struct {
			Type string `json:"type"`
			Hosts []host `json:"hosts"`
		}
		if err := ws.ReadJSON(&report); err != nil || report.Type != "lan_hosts" || len(report.Hosts) != 1 || report.Hosts[0].MAC != target {
			t.Errorf("wrong LAN report %+v, %v", report, err)
			return
		}
		if connections.Add(1) == 1 {
			return // force a disconnect immediately after the first sync
		}
		for _, tc := range []struct{ id, mac, status string; count int }{
			{"one", target, "sent", 5}, {"two", "00:00:00:00:00:00", "failed", 0},
		} {
			if err := ws.WriteJSON(command{Type: "wol_request", RequestID: tc.id, MAC: tc.mac}); err != nil {
				t.Error(err)
				return
			}
			var result struct {
				Type string `json:"type"`
				ID string `json:"request_id"`
				Status string `json:"status"`
				Count int `json:"packets_sent"`
			}
			if err := ws.ReadJSON(&result); err != nil || result.Type != "wol_result" || result.ID != tc.id || result.Status != tc.status || result.Count != tc.count {
				t.Errorf("unexpected wake result %+v, %v", result, err)
				return
			}
		}
		close(finished)
		<-ctx.Done()
	}))
	defer srv.Close()
	client := routerClient{
		binding: binding{Server: srv.URL, RouterID: "home", Token: "router-only"},
		hosts: func() []host { return []host{{target, "192.168.1.25", "PC"}} },
		wake: func(mac string) (int, error) {
			if _, err := magicPacket(mac); err != nil {
				return 0, err
			}
			if mac != target {
				t.Error("wrong wake target")
			}
			sends.Add(1)
			return 5, nil
		},
		status: func(online bool, status string) {
			if strings.Contains(status, "router-only") {
				t.Error("credential exposed in connection status")
			}
		},
	}
	exited := make(chan struct{})
	go func() { defer close(exited); client.run(ctx, time.Millisecond) }()
	select {
	case <-finished:
		cancel()
	case <-ctx.Done():
		t.Fatal("timed out waiting for reconnect and wake acknowledgement")
	}
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("client did not stop on cancellation")
	}
	if connections.Load() != 2 || sends.Load() != 1 {
		t.Fatalf("connections=%d successful sends=%d", connections.Load(), sends.Load())
	}
}

func TestPairingRejectsUnsafeOriginsAndRedirects(t *testing.T) {
	for _, value := range []string{"http://example.org", "http://192.168.0.1", "https://u:p@host", "https://host/other", "wss://host", "https://host?token=value"} {
		if _, err := serverOrigin(value); err == nil {
			t.Errorf("unsafe origin accepted: %s", value)
		}
	}
	var forwarded atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Store(true) }))
	defer other.Close()
	token := strings.Repeat("b", 64)
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/routers" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("direct binding must authenticate with a bearer header")
		}
		var fields map[string]string
		if err := json.NewDecoder(r.Body).Decode(&fields); err != nil || fields["code"] != "" {
			t.Error("unexpected direct binding body")
		}
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	_, err := register(context.Background(), redirect.URL, "identity", "test", "", token)
	if err == nil || forwarded.Load() {
		t.Fatal("router followed pairing redirect")
	}
}

func TestRejectedRouterDoesNotLoop(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "rejected", http.StatusUnauthorized)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var reason string
	client := routerClient{binding: binding{Server: srv.URL, Token: "old"}, status: func(_ bool, status string) { reason = status }}
	client.run(ctx, time.Millisecond)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || requests.Load() != 1 || reason != errRejected.Error() {
		t.Fatalf("rejected credential retried or unclear status: requests=%d status=%q", requests.Load(), reason)
	}
}
