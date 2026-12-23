package relaysvc

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"officeonline/internal/filecrypt"
)

type cacheMeta struct {
	DeviceID    string    `json:"deviceId"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"contentType"`
	Size        int64     `json:"size"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

type Server struct {
	token    string
	listen   string
	maxSize  int64
	cacheDir string
	cacheTTL time.Duration
	maxCache int64

	mu sync.Mutex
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

	s, err := NewServer(token, envOr("RELAY_LISTEN", ":8787"))
	if err != nil {
		return err
	}
	go s.gcLoop()

	server := &http.Server{
		Addr:              s.listen,
		Handler:           withLog(s.Handler()),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("officeonline relay listening on %s, cache dir %s", s.listen, s.cacheDir)
	return server.ListenAndServe()
}

func NewServer(token, listen string) (*Server, error) {
	maxSize := int64(200 << 20)
	if v := strings.TrimSpace(os.Getenv("RELAY_MAX_FILE_MB")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			maxSize = int64(n) << 20
		}
	}
	ttl := 15 * time.Minute
	if v := strings.TrimSpace(os.Getenv("RELAY_CACHE_TTL_SEC")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			ttl = time.Duration(n) * time.Second
		}
	}
	maxCache := int64(2048 << 20)
	if v := strings.TrimSpace(os.Getenv("RELAY_CACHE_MAX_MB")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			maxCache = int64(n) << 20
		}
	}
	cacheDir := envOr("RELAY_CACHE_DIR", "cache")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return nil, fmt.Errorf("无法创建缓存目录: %w", err)
	}
	s := &Server{
		token:    token,
		listen:   listen,
		maxSize:  maxSize,
		cacheDir: cacheDir,
		cacheTTL: ttl,
		maxCache: maxCache,
	}
	s.sweepCache()
	return s, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/v1/agent/ping", s.handlePing)
	mux.HandleFunc("/v1/files", s.handleUpload)
	mux.HandleFunc("/d/", s.handlePublicDownload)
	return mux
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
		log.Printf("%s %s %s", r.Method, redactDownloadPath(r.URL.Path), time.Since(start).Truncate(time.Millisecond))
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
<p>打开文件时，NAS 会先用随机密钥加密文档，再把密文推送到本服务暂存。磁盘缓存中保存的是密文。微软下载时，本服务使用预览地址中的密钥解密并返回明文文档。预览凭证过期后，缓存文件会被删除。请仅预览你有权处理、且可以交给微软在线预览服务处理的文件。</p>
<p>健康检查：<a href="/health">/health</a></p>
</body></html>`)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	cached, bytes := s.cacheStats()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"cached":     cached,
		"cacheBytes": bytes,
	})
}

func (s *Server) authorize(r *http.Request) bool {
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if got == "" {
		got = r.Header.Get("X-Relay-Token")
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
}

func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.authorize(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cacheTtlSec": int(s.cacheTTL.Seconds())})
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.authorize(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	deviceID := strings.TrimSpace(r.Header.Get("X-Device-Id"))
	ticket := strings.TrimSpace(r.Header.Get("X-Ticket"))
	filename := safeCacheName(r.Header.Get("X-File-Name"))
	if !validDeviceID(deviceID) || ticket == "" || len(ticket) > 4096 {
		http.Error(w, "invalid device or ticket", http.StatusBadRequest)
		return
	}
	maxUpload := s.maxSize + 1<<20
	if r.ContentLength > maxUpload {
		http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
		return
	}

	s.mu.Lock()
	_, used := s.cacheStatsLocked()
	s.mu.Unlock()
	if used >= s.maxCache {
		http.Error(w, "relay cache is full", http.StatusInsufficientStorage)
		return
	}

	dir := filepath.Join(s.cacheDir, deviceID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		http.Error(w, "cannot create cache dir", http.StatusInternalServerError)
		return
	}
	key := cacheKey(deviceID, ticket)
	tmpPath := filepath.Join(dir, key+".tmp")
	binPath := filepath.Join(dir, key+".bin")
	metaPath := filepath.Join(dir, key+".json")

	file, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		http.Error(w, "cannot write cache file", http.StatusInternalServerError)
		return
	}
	written, copyErr := io.Copy(file, http.MaxBytesReader(w, r.Body, maxUpload))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		if copyErr != nil && strings.Contains(copyErr.Error(), "http: request body too large") {
			http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "failed to store file", http.StatusBadRequest)
		return
	}
	if written <= 0 {
		_ = os.Remove(tmpPath)
		http.Error(w, "empty file", http.StatusBadRequest)
		return
	}
	if err := verifyEncryptedCacheFile(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		http.Error(w, "encrypted file required", http.StatusBadRequest)
		return
	}

	contentType := strings.TrimSpace(r.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	meta := cacheMeta{
		DeviceID:    deviceID,
		Filename:    filename,
		ContentType: contentType,
		Size:        written,
		ExpiresAt:   time.Now().Add(s.cacheTTL),
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		_ = os.Remove(tmpPath)
		http.Error(w, "cannot write cache metadata", http.StatusInternalServerError)
		return
	}
	if err := os.Rename(tmpPath, binPath); err != nil {
		_ = os.Remove(tmpPath)
		http.Error(w, "cannot commit cache file", http.StatusInternalServerError)
		return
	}
	if err := os.WriteFile(metaPath, raw, 0o600); err != nil {
		_ = os.Remove(binPath)
		http.Error(w, "cannot write cache metadata", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"size":      written,
		"expiresAt": meta.ExpiresAt.Unix(),
	})
}

func (s *Server) handlePublicDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/d/"), "/")
	if len(parts) < 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		http.NotFound(w, r)
		return
	}
	deviceID, ticket, rawKey := parts[0], parts[1], parts[2]
	if !validDeviceID(deviceID) {
		http.NotFound(w, r)
		return
	}
	fileKey, err := filecrypt.DecodeKey(rawKey)
	if err != nil {
		http.Error(w, "invalid file key", http.StatusForbidden)
		return
	}

	meta, binPath, err := s.lookupCache(deviceID, ticket)
	if err != nil {
		http.Error(w, "cached file not found or expired", http.StatusNotFound)
		return
	}
	file, err := os.Open(binPath)
	if err != nil {
		http.Error(w, "cached file not found or expired", http.StatusNotFound)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		http.Error(w, "cached file not found or expired", http.StatusNotFound)
		return
	}
	dec, err := filecrypt.NewDecryptor(file, info.Size(), fileKey)
	if err != nil {
		http.Error(w, "cannot decrypt cached file", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodGet && dec.Size() > 0 {
		probe := make([]byte, 1)
		if _, err := dec.Read(probe); err != nil {
			http.Error(w, "cannot decrypt cached file", http.StatusForbidden)
			return
		}
		if _, err := dec.Seek(0, io.SeekStart); err != nil {
			http.Error(w, "cannot decrypt cached file", http.StatusForbidden)
			return
		}
	}

	filename := meta.Filename
	if len(parts) >= 4 && parts[3] != "" {
		filename = safeCacheName(parts[3])
	}
	w.Header().Set("Content-Type", meta.ContentType)
	w.Header().Set("Content-Disposition", "inline; filename=\""+filename+"\"")
	w.Header().Set("Cache-Control", "private, max-age=30")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, filename, meta.ExpiresAt.Add(-s.cacheTTL), dec)
}

func (s *Server) lookupCache(deviceID, ticket string) (cacheMeta, string, error) {
	key := cacheKey(deviceID, ticket)
	dir := filepath.Join(s.cacheDir, deviceID)
	metaPath := filepath.Join(dir, key+".json")
	binPath := filepath.Join(dir, key+".bin")
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return cacheMeta{}, "", err
	}
	var meta cacheMeta
	if json.Unmarshal(raw, &meta) != nil {
		s.removeCacheFiles(metaPath, binPath)
		return cacheMeta{}, "", fmt.Errorf("invalid cache metadata")
	}
	if time.Now().After(meta.ExpiresAt) {
		s.removeCacheFiles(metaPath, binPath)
		return cacheMeta{}, "", fmt.Errorf("cache expired")
	}
	if _, err := os.Stat(binPath); err != nil {
		s.removeCacheFiles(metaPath, binPath)
		return cacheMeta{}, "", err
	}
	return meta, binPath, nil
}

func (s *Server) gcLoop() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		s.sweepCache()
	}
}

func (s *Server) sweepCache() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = filepath.Walk(s.cacheDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			return nil
		}
		name := info.Name()
		if strings.HasSuffix(name, ".tmp") {
			if time.Since(info.ModTime()) > 10*time.Minute {
				_ = os.Remove(path)
			}
			return nil
		}
		if !strings.HasSuffix(name, ".json") {
			return nil
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		var meta cacheMeta
		binPath := strings.TrimSuffix(path, ".json") + ".bin"
		if json.Unmarshal(raw, &meta) != nil || time.Now().After(meta.ExpiresAt) {
			s.removeCacheFiles(path, binPath)
		}
		return nil
	})
}

func (s *Server) cacheStats() (int, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cacheStatsLocked()
}

func (s *Server) cacheStatsLocked() (int, int64) {
	count := 0
	var total int64
	_ = filepath.Walk(s.cacheDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		if strings.HasSuffix(info.Name(), ".bin") {
			count++
			total += info.Size()
		}
		return nil
	})
	return count, total
}

func (s *Server) removeCacheFiles(metaPath, binPath string) {
	_ = os.Remove(metaPath)
	_ = os.Remove(binPath)
}

func cacheKey(deviceID, ticket string) string {
	sum := sha256.Sum256([]byte(deviceID + "\n" + ticket))
	return hex.EncodeToString(sum[:])
}

func validDeviceID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !unicode.Is(unicode.ASCII_Hex_Digit, r) {
			return false
		}
	}
	return true
}

func safeCacheName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.ReplaceAll(name, "\"", "")
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "document.bin"
	}
	return name
}

func verifyEncryptedCacheFile(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	header := make([]byte, 6)
	if _, err := io.ReadFull(file, header); err != nil {
		return err
	}
	if !filecrypt.LooksEncrypted(header) {
		return fmt.Errorf("plaintext cache rejected")
	}
	return nil
}

func redactDownloadPath(p string) string {
	if !strings.HasPrefix(p, "/d/") {
		return p
	}
	parts := strings.Split(strings.TrimPrefix(p, "/d/"), "/")
	if len(parts) >= 3 && parts[2] != "" {
		parts[2] = "key"
	}
	return "/d/" + strings.Join(parts, "/")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
