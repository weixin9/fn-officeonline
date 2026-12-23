package relaysvc

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type device struct {
	ID       string
	LastSeen time.Time
	jobs     chan fetchJob
}

type fetchJob struct {
	ID       string `json:"id"`
	Ticket   string `json:"ticket"`
	Filename string `json:"filename"`
}

type pendingFetch struct {
	job      fetchJob
	deviceID string
	ready    chan struct{}
	body     io.ReadCloser
	header   http.Header
	errMsg   string
	created  time.Time
	mu       sync.Mutex
}

type Server struct {
	token   string
	listen  string
	maxSize int64

	mu      sync.Mutex
	devices map[string]*device
	pending map[string]*pendingFetch
}

func Run() error {
	token := strings.TrimSpace(os.Getenv("RELAY_TOKEN"))
	if token == "" {
		if raw, err := os.ReadFile(envOr("RELAY_TOKEN_FILE", "relay.token")); err == nil {
			token = strings.TrimSpace(string(raw))
		}
	}
	if token == "" {
		return fmt.Errorf("请通过环境变量 RELAY_TOKEN 或文件 relay.token 设置中继令牌")
	}
	listen := envOr("RELAY_LISTEN", ":8787")
	maxSize := int64(200 << 20)
	if v := strings.TrimSpace(os.Getenv("RELAY_MAX_FILE_MB")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			maxSize = int64(n) << 20
		}
	}

	s := &Server{
		token:   token,
		listen:  listen,
		maxSize: maxSize,
		devices: map[string]*device{},
		pending: map[string]*pendingFetch{},
	}
	go s.gcLoop()

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/v1/agent/register", s.handleRegister)
	mux.HandleFunc("/v1/agent/poll", s.handlePoll)
	mux.HandleFunc("/v1/agent/jobs/", s.handleJobUpload)
	mux.HandleFunc("/d/", s.handlePublicDownload)

	server := &http.Server{
		Addr:              listen,
		Handler:           withLog(mux),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("officeonline relay listening on %s", listen)
	return server.ListenAndServe()
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func withLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if !strings.HasPrefix(r.URL.Path, "/v1/agent/poll") {
			log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Truncate(time.Millisecond))
		}
	})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>Office Online 中继</title>
<style>body{font-family:sans-serif;max-width:720px;margin:48px auto;padding:0 20px;line-height:1.6;color:#222}
h1{color:#d83b01}</style></head>
<body>
<h1>Office Online 中继服务</h1>
<p>该服务用于在飞牛 NAS 无法被公网直接访问时，协助微软 Office Online 获取待预览文档。</p>
<p>文档内容仅在预览过程中经本服务转发，默认不落盘保存。请仅预览你有权处理、且可以交给微软在线预览服务处理的文件。</p>
<p>健康检查：<a href="/health">/health</a></p>
</body></html>`)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	n := 0
	now := time.Now()
	for _, d := range s.devices {
		if now.Sub(d.LastSeen) < 45*time.Second {
			n++
		}
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "devices": n})
}

func (s *Server) authorize(r *http.Request) bool {
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if got == "" {
		got = r.Header.Get("X-Relay-Token")
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.authorize(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req struct {
		DeviceID string `json:"deviceId"`
		Version  string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil || strings.TrimSpace(req.DeviceID) == "" {
		http.Error(w, "invalid device", http.StatusBadRequest)
		return
	}
	s.touchDevice(req.DeviceID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pollTimeoutSec": 25})
}

func (s *Server) handlePoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.authorize(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	deviceID := strings.TrimSpace(r.URL.Query().Get("deviceId"))
	if deviceID == "" {
		http.Error(w, "missing deviceId", http.StatusBadRequest)
		return
	}
	dev := s.touchDevice(deviceID)
	timer := time.NewTimer(25 * time.Second)
	defer timer.Stop()
	select {
	case job := <-dev.jobs:
		writeJSON(w, http.StatusOK, job)
	case <-timer.C:
		w.WriteHeader(http.StatusNoContent)
	case <-r.Context().Done():
		return
	}
}

func (s *Server) handleJobUpload(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/v1/agent/jobs/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	jobID, action := parts[0], parts[1]
	s.mu.Lock()
	pending := s.pending[jobID]
	s.mu.Unlock()
	if pending == nil {
		http.Error(w, "job not found", http.StatusNotFound)
		return
	}
	if action == "error" {
		var req struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		pending.mu.Lock()
		pending.errMsg = req.Error
		if pending.errMsg == "" {
			pending.errMsg = "nas failed to provide file"
		}
		pending.mu.Unlock()
		closeOnce(pending.ready)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if action != "body" || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	if r.ContentLength > s.maxSize {
		http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
		return
	}
	pending.mu.Lock()
	pending.header = r.Header.Clone()
	pending.body = http.MaxBytesReader(w, r.Body, s.maxSize)
	pending.mu.Unlock()
	closeOnce(pending.ready)

	// Keep the NAS upload open until the public download finishes or times out.
	deadline := time.Now().Add(70 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		_, still := s.pending[jobID]
		s.mu.Unlock()
		if !still {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePublicDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/d/"), "/")
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	deviceID, ticket := parts[0], parts[1]
	filename := "document.bin"
	if len(parts) >= 3 && parts[2] != "" {
		filename = parts[2]
	}
	if !s.deviceOnline(deviceID) {
		http.Error(w, "NAS relay agent is offline", http.StatusBadGateway)
		return
	}

	jobID := newID()
	pending := &pendingFetch{
		job: fetchJob{
			ID:       jobID,
			Ticket:   ticket,
			Filename: filename,
		},
		deviceID: deviceID,
		ready:    make(chan struct{}),
		created:  time.Now(),
	}
	s.mu.Lock()
	s.pending[jobID] = pending
	dev := s.devices[deviceID]
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, jobID)
		s.mu.Unlock()
		if pending.body != nil {
			_ = pending.body.Close()
		}
	}()

	select {
	case dev.jobs <- pending.job:
	case <-time.After(8 * time.Second):
		http.Error(w, "NAS relay agent is busy or offline", http.StatusGatewayTimeout)
		return
	}

	select {
	case <-pending.ready:
	case <-time.After(50 * time.Second):
		http.Error(w, "timed out waiting for NAS file", http.StatusGatewayTimeout)
		return
	case <-r.Context().Done():
		return
	}
	pending.mu.Lock()
	errMsg := pending.errMsg
	body := pending.body
	header := pending.header
	pending.mu.Unlock()
	if errMsg != "" {
		http.Error(w, errMsg, http.StatusBadGateway)
		return
	}
	if body == nil {
		http.Error(w, "empty file stream", http.StatusBadGateway)
		return
	}

	contentType := header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "inline; filename=\""+filename+"\"")
	w.Header().Set("Cache-Control", "private, max-age=30")
	if size := header.Get("Content-Length"); size != "" {
		w.Header().Set("Content-Length", size)
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = io.Copy(w, body)
}

func (s *Server) touchDevice(id string) *device {
	s.mu.Lock()
	defer s.mu.Unlock()
	dev := s.devices[id]
	if dev == nil {
		dev = &device{ID: id, jobs: make(chan fetchJob, 8)}
		s.devices[id] = dev
	}
	dev.LastSeen = time.Now()
	return dev
}

func (s *Server) deviceOnline(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	dev := s.devices[id]
	return dev != nil && time.Since(dev.LastSeen) < 45*time.Second
}

func (s *Server) gcLoop() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now()
		s.mu.Lock()
		for id, dev := range s.devices {
			if now.Sub(dev.LastSeen) > 2*time.Minute {
				delete(s.devices, id)
			}
		}
		for id, job := range s.pending {
			if now.Sub(job.created) > 2*time.Minute {
				delete(s.pending, id)
			}
		}
		s.mu.Unlock()
	}
}

func closeOnce(ch chan struct{}) {
	defer func() { recover() }()
	close(ch)
}

func newID() string {
	return strconv.FormatInt(time.Now().UnixNano(), 36) + strconv.Itoa(os.Getpid())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
