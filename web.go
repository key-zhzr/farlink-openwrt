package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"strings"
)

//go:embed status.html
var pageSource string

var page = template.Must(template.New("status").Parse(pageSource))

type pageData struct {
	Version, CSRF, Identity, ID, Server, Name, Interface string
	Online bool
	Status, Discovery, Notice string
	Hosts []host
}

func (d *daemon) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		d.mu.RLock()
		data := pageData{Version: version, CSRF: d.csrf, Identity: d.binding.Identity, ID: d.binding.RouterID,
			Server: d.binding.Server, Name: d.name, Interface: d.iface, Status: d.status, Online: d.online,
			Hosts: d.hosts, Discovery: d.discovery}
		d.mu.RUnlock()
		if data.Server == "" {
			data.Server = d.server
		}
		switch r.URL.Query().Get("result") {
		case "paired":
			data.Notice = "Router paired. Refresh to see connection status."
		case "forgotten":
			data.Notice = "Local credential removed. Also remove the router from your Farlink account."
		case "sent":
			data.Notice = "Magic packet sent. Check the target PC for power-on."
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = page.Execute(w, data)
	})
	mux.HandleFunc("POST /bind", func(w http.ResponseWriter, r *http.Request) {
		if err := d.pair(r.Context(), r.PostForm.Get("server"), r.PostForm.Get("credential")); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/?result=paired", http.StatusSeeOther)
	})
	mux.HandleFunc("POST /forget", func(w http.ResponseWriter, r *http.Request) {
		if err := d.forget(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/?result=forgotten", http.StatusSeeOther)
	})
	mux.HandleFunc("POST /wake", func(w http.ResponseWriter, r *http.Request) {
		if _, err := d.wake(r.PostForm.Get("mac")); err != nil {
			http.Error(w, fmt.Sprintf("Wake failed: %v", err), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/?result=sent", http.StatusSeeOther)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if !net.ParseIP(host).IsLoopback() && !strings.EqualFold(host, "localhost") {
			http.Error(w, "Use the loopback address", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			if err := r.ParseForm(); err != nil || r.PostForm.Get("csrf") != d.csrf {
				http.Error(w, "Reload the setup page and try again", http.StatusForbidden)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}
