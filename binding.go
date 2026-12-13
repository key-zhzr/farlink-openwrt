package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Persist only the router-scoped credential. Pairing codes and user access
// tokens live for one HTTP request and are never sent on the WebSocket.
type binding struct {
	Identity string `json:"identity"`
	Server   string `json:"server,omitempty"`
	RouterID string `json:"router_id,omitempty"`
	Token    string `json:"token,omitempty"`
}

func randomID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func loadBinding(path string) (binding, error) {
	var b binding
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if b.Identity, err = randomID(); err != nil {
			return b, err
		}
		return b, b.save(path)
	}
	if err != nil {
		return b, err
	}
	if err := json.Unmarshal(data, &b); err != nil || b.Identity == "" || (b.RouterID == "") != (b.Token == "") {
		return b, errors.New("invalid router state file")
	}
	if b.Token != "" {
		b.Server, err = serverOrigin(b.Server)
	}
	return b, err
}

func (b binding) save(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".binding-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func serverOrigin(value string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") || (u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback())) {
		return "", errors.New("enter an HTTPS server address without a path, for example https://farlink.example:9099")
	}
	return u.Scheme + "://" + u.Host, nil
}

func register(ctx context.Context, server, identity, name, lanMAC, credential string) (binding, error) {
	var b binding
	origin, err := serverOrigin(server)
	if err != nil {
		return b, err
	}
	credential = strings.TrimSpace(credential)
	data := map[string]string{"identity": identity, "name": name, "lan_mac": lanMAC}
	endpoint := "/api/v1/routers"
	switch len(credential) {
	case 12:
		data["code"] = credential
		endpoint += "/bind"
	case 64:
		// Direct account registration for users with a signed-in session.
	default:
		return b, errors.New("enter a pairing code or an account access token")
	}
	body, err := json.Marshal(data)
	if err != nil {
		return b, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+endpoint, bytes.NewReader(body))
	if err != nil {
		return b, err
	}
	req.Header.Set("Content-Type", "application/json")
	if len(credential) == 64 {
		req.Header.Set("Authorization", "Bearer "+credential)
	}
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := client.Do(req)
	if err != nil {
		return b, fmt.Errorf("cannot connect to Farlink: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		return b, fmt.Errorf("pairing refused (HTTP %d). Check the server and obtain a new code", res.StatusCode)
	}
	var result struct {
		ID    string `json:"router_id"`
		Token string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&result); err != nil || result.ID == "" || len(result.Token) != 64 {
		return b, errors.New("invalid pairing response")
	}
	// Derive /router/ws from the verified origin so a proxy header or a bad
	// redirect cannot move the bearer credential to another host.
	return binding{Identity: identity, Server: origin, RouterID: result.ID, Token: result.Token}, nil
}
