package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalStatusPairWakeAndForget(t *testing.T) {
	const code = "ab12cd34ef56"
	const target = "02:11:22:33:44:55"
	token := strings.Repeat("a", 64)
	path := filepath.Join(t.TempDir(), "state", "binding.json")
	initial, err := loadBinding(path)
	if err != nil || initial.Identity == "" {
		t.Fatalf("generate initial identity: %v", err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/router/ws" {
			http.Error(w, "server unavailable", http.StatusServiceUnavailable)
			return
		}
		var req map[string]string
		if r.URL.Path != "/api/v1/routers/bind" || r.Header.Get("Authorization") != "" ||
			json.NewDecoder(r.Body).Decode(&req) != nil || req["code"] != code || req["identity"] != initial.Identity {
			t.Error("pairing code or identity did not reach bind endpoint")
			http.Error(w, "bad pairing", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"token": token, "router_id": "router-1", "ws_url": "wss://untrusted.invalid/router/ws"})
	}))
	defer api.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var sent string
	d := &daemon{ctx: ctx, path: path, csrf: "local-form-key", name: "Living room", binding: initial,
		hosts: []host{{target, "192.168.1.100", "<script>PC</script>"}},
		wake: func(mac string) (int, error) { sent = mac; return 4, nil },
	}
	handler := d.handler()
	request := func(method, path string, values url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1:9098"+path, strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	before := request("GET", "/", nil).Body.String()
	if !strings.Contains(before, initial.Identity) || !strings.Contains(before, d.csrf) || strings.Contains(before, "<script>") || !strings.Contains(before, "&lt;script&gt;") {
		t.Fatal("setup page missing identity, CSRF protection or escaped hostname")
	}
	if w := request("POST", "/wake", url.Values{"mac": {target}}); w.Code != http.StatusForbidden || sent != "" {
		t.Fatal("wake without CSRF token was accepted")
	}
	badHost := httptest.NewRecorder()
	handler.ServeHTTP(badHost, httptest.NewRequest("GET", "http://example.org/", nil))
	if badHost.Code != http.StatusForbidden {
		t.Fatal("untrusted Host header reached setup page")
	}
	if w := request("POST", "/bind", url.Values{"csrf": {d.csrf}, "server": {api.URL}, "credential": {code}}); w.Code != http.StatusSeeOther {
		t.Fatalf("pairing failed: %d %s", w.Code, w.Body.String())
	}
	state, err := loadBinding(path)
	if err != nil || state.Token != token || state.Server != api.URL || state.RouterID != "router-1" || state.Identity != initial.Identity {
		t.Fatalf("invalid saved router identity: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm()&077 != 0 {
		t.Fatal("router state must remain private")
	}
	after := request("GET", "/", nil).Body.String()
	if !strings.Contains(after, state.RouterID) || strings.Contains(after, code) || strings.Contains(after, token) {
		t.Fatal("paired status is missing or exposes credentials")
	}
	if w := request("POST", "/wake", url.Values{"csrf": {d.csrf}, "mac": {target}}); w.Code != http.StatusSeeOther || sent != target {
		t.Fatal("local wake failed")
	}
	if w := request("POST", "/forget", url.Values{"csrf": {d.csrf}}); w.Code != http.StatusSeeOther {
		t.Fatal("failed to forget pairing")
	}
	forgotten, err := loadBinding(path)
	if err != nil || forgotten != initial {
		t.Fatal("forgetting a binding must remove only the server credential and preserve local identity")
	}
}
