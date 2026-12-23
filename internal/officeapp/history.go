package officeapp

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

const historyLimit = 20

var uidSafe = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

type historyItem struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	DisplayPath string `json:"displayPath"`
	ViewedAt    int64  `json:"viewedAt"`
}

type historyStore struct {
	mu  sync.Mutex
	dir string
}

func newHistoryStore(dataDir string) *historyStore {
	dir := filepath.Join(dataDir, "history")
	_ = os.MkdirAll(dir, 0o755)
	return &historyStore{dir: dir}
}

func (h *historyStore) fileFor(uid string) string {
	safe := uidSafe.ReplaceAllString(uid, "_")
	if safe == "" {
		safe = "unknown"
	}
	return filepath.Join(h.dir, safe+".json")
}

func (h *historyStore) List(uid string) []historyItem {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.readLocked(uid)
}

func (h *historyStore) Add(uid, filePath, displayPath string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	items := h.readLocked(uid)
	next := []historyItem{{
		Path:        filePath,
		Name:        path.Base(filePath),
		DisplayPath: displayPath,
		ViewedAt:    time.Now().Unix(),
	}}
	for _, item := range items {
		if item.Path == filePath {
			continue
		}
		next = append(next, item)
		if len(next) >= historyLimit {
			break
		}
	}
	_ = h.writeLocked(uid, next)
}

func (h *historyStore) Clear(uid string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	_ = os.Remove(h.fileFor(uid))
}

func (h *historyStore) readLocked(uid string) []historyItem {
	raw, err := os.ReadFile(h.fileFor(uid))
	if err != nil {
		return []historyItem{}
	}
	var items []historyItem
	if json.Unmarshal(raw, &items) != nil {
		return []historyItem{}
	}
	return items
}

func (h *historyStore) writeLocked(uid string, items []historyItem) error {
	raw, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(h.fileFor(uid), raw, 0o600)
}
