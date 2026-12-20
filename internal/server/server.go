package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/FrozenAil/PortKnife/internal/collector"
	"github.com/FrozenAil/PortKnife/internal/model"
	"github.com/FrozenAil/PortKnife/internal/surgeon"
	"github.com/FrozenAil/PortKnife/web"
)

const Version = "0.1.0"

// Server exposes PortKnife's HTTP/SSE API and embedded Web UI.
type Server struct {
	Collector collector.Collector
	Surgeon   *surgeon.Surgeon
	StartedAt time.Time
	Version   string

	mux       *http.ServeMux
	mu        sync.Mutex
	actionChs map[chan model.ActionEvent]struct{}
}

// New constructs a new PortKnife HTTP/SSE Server.
func New(c collector.Collector, s *surgeon.Surgeon) *Server {
	srv := &Server{
		Collector: c,
		Surgeon:   s,
		StartedAt: time.Now(),
		Version:   Version,
		mux:       http.NewServeMux(),
		actionChs: make(map[chan model.ActionEvent]struct{}),
	}
	srv.routes()
	return srv
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/snapshot", s.handleSnapshot)
	s.mux.HandleFunc("GET /api/events", s.handleEvents)
	s.mux.HandleFunc("GET /api/locks", s.handleLocks)
	s.mux.HandleFunc("POST /api/kill", s.handleKill)
	s.mux.HandleFunc("POST /api/restart", s.handleRestart)
	s.mux.HandleFunc("POST /api/sweep", s.handleSweep)

	if staticFS, err := web.StaticFS(); err == nil {
		fileServer := http.FileServer(http.FS(staticFS))
		s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "endpoint not found"})
				return
			}
			// SPA fallback to index.html when file doesn't exist in embed.
			clean := strings.TrimPrefix(r.URL.Path, "/")
			if clean == "" {
				fileServer.ServeHTTP(w, r)
				return
			}
			if _, err := fs.Stat(staticFS, clean); err != nil {
				r.URL.Path = "/"
			}
			fileServer.ServeHTTP(w, r)
		})
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	host, _ := os.Hostname()
	writeJSON(w, http.StatusOK, model.HealthResponse{
		OK:        true,
		Version:   s.Version,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		Hostname:  host,
		UptimeSec: int64(time.Since(s.StartedAt).Seconds()),
	})
}

func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	snap, err := s.Collector.Snapshot(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	portFilter, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("port")))
	qFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if portFilter > 0 || qFilter != "" {
		snap = FilterSnapshot(snap, portFilter, qFilter)
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	actionCh := s.subscribeActions()
	defer s.unsubscribeActions(actionCh)

	sendSnapshot := func() bool {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		snap, err := s.Collector.Snapshot(ctx)
		if err != nil {
			return false
		}
		data, err := json.Marshal(snap)
		if err != nil {
			return false
		}
		_, err = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", data)
		if err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	// Send initial snapshot immediately.
	sendSnapshot()

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if !sendSnapshot() {
				return
			}
		case evt := <-actionCh:
			data, err := json.Marshal(evt)
			if err == nil {
				_, _ = fmt.Fprintf(w, "event: action\ndata: %s\n\n", data)
				flusher.Flush()
			}
			sendSnapshot()
		}
	}
}

func (s *Server) handleLocks(w http.ResponseWriter, r *http.Request) {
	targetPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if targetPath == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "missing required query param: path"})
		return
	}
	resp, err := s.Collector.FindLocks(r.Context(), targetPath)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleKill(w http.ResponseWriter, r *http.Request) {
	var req model.KillRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid JSON body"})
		return
	}
	resp, err := s.Surgeon.Kill(r.Context(), req)
	if err != nil && resp == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastAction(model.ActionEvent{
		Type:    "kill",
		Target:  fmt.Sprintf("pid:%d", req.PID),
		OK:      resp.OK,
		Message: resp.Message,
	})
	status := http.StatusOK
	if !resp.OK {
		status = http.StatusConflict
	}
	writeJSON(w, status, resp)
}

func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	var req model.RestartRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid JSON body"})
		return
	}
	resp, err := s.Surgeon.Restart(r.Context(), req)
	if err != nil && resp == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastAction(model.ActionEvent{
		Type:    "restart",
		Target:  fmt.Sprintf("pid:%d", resp.OldPID),
		OK:      resp.OK,
		Message: resp.Message,
	})
	status := http.StatusOK
	if !resp.OK {
		status = http.StatusInternalServerError
	}
	writeJSON(w, status, resp)
}

func (s *Server) handleSweep(w http.ResponseWriter, r *http.Request) {
	var req model.SweepRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	resp, err := s.Surgeon.Sweep(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.broadcastAction(model.ActionEvent{
		Type:    "sweep",
		Target:  fmt.Sprintf("%d orphan(s)", resp.SweptCount),
		OK:      resp.OK,
		Message: fmt.Sprintf("Swept %d process(es), freed %.1f MB", resp.SweptCount, resp.FreedMemoryMB),
	})
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) subscribeActions() chan model.ActionEvent {
	ch := make(chan model.ActionEvent, 8)
	s.mu.Lock()
	s.actionChs[ch] = struct{}{}
	s.mu.Unlock()
	return ch
}

func (s *Server) unsubscribeActions(ch chan model.ActionEvent) {
	s.mu.Lock()
	delete(s.actionChs, ch)
	s.mu.Unlock()
}

func (s *Server) broadcastAction(evt model.ActionEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.actionChs {
		select {
		case ch <- evt:
		default:
		}
	}
}

// FilterSnapshot returns a copy of snap filtered by optional port and substring query.
func FilterSnapshot(snap *model.Snapshot, port int, q string) *model.Snapshot {
	if snap == nil {
		return nil
	}
	q = strings.ToLower(strings.TrimSpace(q))
	filteredPorts := make([]model.PortEntry, 0, len(snap.Ports))
	for _, p := range snap.Ports {
		if port > 0 && p.Port != port {
			continue
		}
		if q != "" {
			hay := strings.ToLower(strings.Join([]string{
				p.ProcessName, p.Command, p.Git.RepoName, p.Git.Branch, p.Docker.ContainerName, p.CWD, strconv.Itoa(p.Port),
			}, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		filteredPorts = append(filteredPorts, p)
	}

	filteredOrphans := make([]model.OrphanEntry, 0, len(snap.Orphans))
	for _, o := range snap.Orphans {
		if q != "" {
			hay := strings.ToLower(strings.Join([]string{o.Name, o.Command, o.Kind, o.GitRepo, o.CWD}, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		filteredOrphans = append(filteredOrphans, o)
	}

	out := *snap
	out.Ports = filteredPorts
	out.Orphans = filteredOrphans
	out.Graph = collector.BuildGraph(filteredPorts, filteredOrphans)
	return &out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
