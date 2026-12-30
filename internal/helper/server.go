// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

// Handler serves the helper's jobs. Who may call it is decided by the
// socket's file permissions.
func (h *Helper) Handler() http.Handler {
	mux := http.NewServeMux()
	var mu sync.Mutex // one request at a time
	mux.HandleFunc("GET /v1/update", func(w http.ResponseWriter, r *http.Request) {
		s, err := h.Status(r.Context())
		h.reply(w, http.StatusOK, s, err)
	})
	mux.HandleFunc("POST /v1/update", func(w http.ResponseWriter, r *http.Request) {
		var req UpdateRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			h.reply(w, 0, nil, userErrorf("malformed request"))
			return
		}
		mu.Lock()
		defer mu.Unlock()
		// Finish even if the panel hangs up half-way.
		s, err := h.Prepare(context.WithoutCancel(r.Context()), req)
		h.reply(w, http.StatusAccepted, s, err)
	})
	mux.HandleFunc("POST /v1/firewall", func(w http.ResponseWriter, r *http.Request) {
		var req FirewallRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			h.reply(w, 0, nil, userErrorf("malformed request"))
			return
		}
		mu.Lock()
		defer mu.Unlock()
		res, err := h.Firewall(context.WithoutCancel(r.Context()), req)
		h.reply(w, http.StatusOK, res, err)
	})
	mux.HandleFunc("POST /v1/gate", func(w http.ResponseWriter, r *http.Request) {
		var req GateRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)) // room for every network's name
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			h.reply(w, 0, nil, userErrorf("malformed request"))
			return
		}
		mu.Lock()
		defer mu.Unlock()
		res, err := h.Gate(context.WithoutCancel(r.Context()), req)
		h.reply(w, http.StatusOK, res, err)
	})
	mux.HandleFunc("GET /v1/tailscale", func(w http.ResponseWriter, _ *http.Request) {
		s, err := h.TailscaleStatus()
		h.reply(w, http.StatusOK, s, err)
	})
	mux.HandleFunc("POST /v1/tailscale", func(w http.ResponseWriter, r *http.Request) {
		var req TailscaleRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			h.reply(w, 0, nil, userErrorf("malformed request"))
			return
		}
		mu.Lock()
		defer mu.Unlock()
		s, err := h.TailscaleDo(context.WithoutCancel(r.Context()), req)
		h.reply(w, http.StatusOK, s, err)
	})
	mux.HandleFunc("GET /v1/compressed-memory", func(w http.ResponseWriter, _ *http.Request) {
		s, err := h.Memory()
		h.reply(w, http.StatusOK, s, err)
	})
	mux.HandleFunc("POST /v1/compressed-memory", func(w http.ResponseWriter, r *http.Request) {
		var req MemoryRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			h.reply(w, 0, nil, userErrorf("malformed request"))
			return
		}
		mu.Lock()
		defer mu.Unlock()
		s, err := h.SetMemory(context.WithoutCancel(r.Context()), req)
		h.reply(w, http.StatusOK, s, err)
	})
	return mux
}

func (h *Helper) reply(w http.ResponseWriter, status int, body any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		h.Log.Warn("request refused", "err", err)
		var ue userError
		if errors.As(err, &ue) {
			status, body = http.StatusConflict, errorBody{ue.msg}
		} else {
			status, body = http.StatusInternalServerError, errorBody{"the helper failed: see journalctl -u hearthkeep-helper"}
		}
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// ActivationListener returns the socket systemd passed to this process.
func ActivationListener() (net.Listener, error) {
	pid, _ := strconv.Atoi(os.Getenv("LISTEN_PID"))
	n, _ := strconv.Atoi(os.Getenv("LISTEN_FDS"))
	if pid != os.Getpid() || n != 1 {
		return nil, errors.New("not started by hearthkeep-helper.socket")
	}
	f := os.NewFile(3, "helper.sock")
	defer func() { _ = f.Close() }()
	return net.FileListener(f)
}

// Serve answers requests until ctx ends or nothing was asked for idle;
// systemd starts the helper again on the next connection.
func (h *Helper) Serve(ctx context.Context, lis net.Listener, idle time.Duration) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	t := time.AfterFunc(idle, cancel)
	next := h.Handler()
	srv := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       10 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Reset(idle)
			next.ServeHTTP(w, r)
			t.Reset(idle)
		}),
	}
	go func() { //nolint:gosec // ctx has ended by then; shutdown needs its own
		<-ctx.Done()
		sctx, c := context.WithTimeout(context.Background(), time.Minute)
		defer c()
		_ = srv.Shutdown(sctx)
	}()
	if err := srv.Serve(lis); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
