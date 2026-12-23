package officeapp

import (
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
)

func (a *App) downloadMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "officeonline-download"})
	})
	mux.HandleFunc("/d/", a.handleDownload)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Office Online download endpoint", http.StatusNotFound)
	})
	return mux
}

func (a *App) handleDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/d/"), "/")
	if len(parts) < 1 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	payload, ok := verifyTicket(a.store.secret, parts[0])
	if !ok {
		http.Error(w, "ticket expired or invalid", http.StatusForbidden)
		return
	}
	if len(parts) >= 2 && parts[1] != "" {
		want := safeDownloadName(payload.Name)
		got := safeDownloadName(path.Base(parts[1]))
		if !strings.EqualFold(want, got) && !strings.EqualFold(payload.Name, parts[1]) {
			// Filename is informational for Office Online; still serve if ticket is valid.
		}
	}
	serveLocalFile(w, r, payload.Path, payload.Name)
}

func serveLocalFile(w http.ResponseWriter, r *http.Request, filePath, downloadName string) {
	file, err := os.Open(filePath)
	if err != nil {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}

	name := safeDownloadName(downloadName)
	w.Header().Set("Content-Type", mimeFor(name))
	w.Header().Set("Content-Disposition", "inline; filename=\""+name+"\"")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if r.Method == http.MethodHead {
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		w.WriteHeader(http.StatusOK)
		return
	}

	rangeHeader := r.Header.Get("Range")
	if rangeHeader == "" {
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		_, _ = io.Copy(w, file)
		return
	}
	http.ServeContent(w, r, name, info.ModTime(), file)
}
