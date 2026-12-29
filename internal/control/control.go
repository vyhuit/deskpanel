// Package control is the tiny, optional HTTP API that turns the panel on or off from another program.
//
//	GET  /screen               → {"on":true,"panel_ok":true,"scene":"calm",...}
//	POST /screen {"on":false}  → same, after the panel has followed
//
// Only callers whose source IP is in the allow list are served; there is no other authentication, so
// listen on loopback or on a network whose source addresses you trust. POST requires
// Content-Type application/json, which a cross-site HTML form cannot send (CSRF).
package control

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/vyhuit/deskpanel/internal/app"
)

// Wait is how long a request waits for the main loop (it may be inside a slow fetch of the source).
var Wait = 15 * time.Second

// ParseAllow turns ["192.0.2.10", "127.0.0.1"] into a set of IPs.
func ParseAllow(list []string) (map[string]bool, error) {
	m := map[string]bool{}
	for _, f := range list {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		ip := net.ParseIP(f)
		if ip == nil {
			return nil, errors.New("control: bad IP in allow list: " + f)
		}
		m[ip.String()] = true
	}
	return m, nil
}

// Handler serves /screen, forwarding requests to the loop over reqs.
func Handler(reqs chan<- app.ScreenReq, allow map[string]bool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/screen", func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if err != nil || ip == nil || !allow[ip.String()] {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var req app.ScreenReq
		switch r.Method {
		case http.MethodGet:
		case http.MethodPost:
			if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
				return
			}
			var body struct {
				On *bool `json:"on"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 256)).Decode(&body); err != nil || body.On == nil {
				http.Error(w, `body must be {"on": true|false}`, http.StatusBadRequest)
				return
			}
			req.On = body.On
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		req.Reply = make(chan app.ScreenState, 1)
		t := time.NewTimer(Wait)
		defer t.Stop()
		select {
		case reqs <- req:
		case <-t.C:
			http.Error(w, "deskpanel busy", http.StatusServiceUnavailable)
			return
		case <-r.Context().Done():
			return
		}
		select {
		case st := <-req.Reply:
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(st)
		case <-t.C:
			http.Error(w, "deskpanel busy", http.StatusServiceUnavailable)
		case <-r.Context().Done():
		}
	})
	return mux
}

// Serve listens on addr until ctx is cancelled. A failed listen is logged and retried every 30 s;
// it never stops the screen itself (the API is a convenience, the panel is the product).
func Serve(ctx context.Context, addr string, h http.Handler, logf func(string, ...any)) {
	if logf == nil {
		logf = log.Printf
	}
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: Wait + 5*time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 8 << 10}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	for {
		err := srv.ListenAndServe()
		if ctx.Err() != nil || errors.Is(err, http.ErrServerClosed) {
			return
		}
		logf("control: %v (retry in 30 s)", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}
