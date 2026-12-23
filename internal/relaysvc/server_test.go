package relaysvc

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"officeonline/internal/filecrypt"
)

func encryptBody(t *testing.T, plain []byte) ([]byte, string) {
	t.Helper()
	key, err := filecrypt.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := filecrypt.Encrypt(&buf, bytes.NewReader(plain), key, int64(len(plain))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), filecrypt.EncodeKey(key)
}

func uploadCache(t *testing.T, baseURL, ticket string, body []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, baseURL+"/v1/files", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer test-token")
	req.Header.Set("X-Device-Id", "abcd1234")
	req.Header.Set("X-Ticket", ticket)
	req.Header.Set("X-File-Name", "demo.docx")
	req.Header.Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("upload status %d: %s", resp.StatusCode, raw)
	}
}

func TestUploadThenDownloadFromDiskCache(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RELAY_CACHE_DIR", dir)
	t.Setenv("RELAY_CACHE_TTL_SEC", "60")
	s, err := NewServer("test-token", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	plain := []byte("PK fake-docx-content")
	cipherBody, fileKey := encryptBody(t, plain)
	uploadCache(t, srv.URL, "ticket-one", cipherBody)

	entries, err := os.ReadDir(filepath.Join(dir, "abcd1234"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected cached files, got %d", len(entries))
	}
	var cached []byte
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".bin" {
			cached, err = os.ReadFile(filepath.Join(dir, "abcd1234", entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if bytes.Contains(cached, plain) {
		t.Fatal("cache file contains plaintext")
	}

	got, err := http.Get(srv.URL + "/d/abcd1234/ticket-one/" + fileKey + "/demo.docx")
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	if got.StatusCode != http.StatusOK {
		t.Fatalf("download status %d", got.StatusCode)
	}
	raw, _ := io.ReadAll(got.Body)
	if !bytes.Equal(raw, plain) {
		t.Fatalf("download body mismatch: %q", raw)
	}

	again, err := http.Get(srv.URL + "/d/abcd1234/ticket-one/" + fileKey + "/demo.docx")
	if err != nil {
		t.Fatal(err)
	}
	defer again.Body.Close()
	if again.StatusCode != http.StatusOK {
		t.Fatalf("retry download status %d", again.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/d/abcd1234/ticket-one/"+fileKey+"/demo.docx", nil)
	req.Header.Set("Range", "bytes=3-8")
	part, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer part.Body.Close()
	if part.StatusCode != http.StatusPartialContent {
		t.Fatalf("range status %d", part.StatusCode)
	}
	partBody, _ := io.ReadAll(part.Body)
	if !bytes.Equal(partBody, plain[3:9]) {
		t.Fatalf("range body mismatch: %q", partBody)
	}
}

func TestPlaintextUploadRejected(t *testing.T) {
	t.Setenv("RELAY_CACHE_DIR", t.TempDir())
	s, err := NewServer("test-token", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/files", bytes.NewReader([]byte("plain-docx")))
	req.Header.Set("Authorization", "Bearer test-token")
	req.Header.Set("X-Device-Id", "abcd1234")
	req.Header.Set("X-Ticket", "plain")
	req.Header.Set("X-File-Name", "a.docx")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("got %d", resp.StatusCode)
	}
}

func TestDownloadMissingCache(t *testing.T) {
	t.Setenv("RELAY_CACHE_DIR", t.TempDir())
	s, err := NewServer("test-token", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	_, fileKey := encryptBody(t, []byte("x"))
	resp, err := http.Get(srv.URL + "/d/abcd1234/missing-ticket/" + fileKey + "/demo.docx")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("got %d", resp.StatusCode)
	}
}

func TestExpiredCacheIsRejected(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RELAY_CACHE_DIR", dir)
	t.Setenv("RELAY_CACHE_TTL_SEC", "1")
	s, err := NewServer("test-token", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	cipherBody, fileKey := encryptBody(t, []byte("hello"))
	uploadCache(t, srv.URL, "expire-me", cipherBody)

	time.Sleep(1100 * time.Millisecond)
	got, err := http.Get(srv.URL + "/d/abcd1234/expire-me/" + fileKey + "/a.docx")
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	if got.StatusCode != http.StatusNotFound {
		t.Fatalf("expired download status %d", got.StatusCode)
	}
}

func TestPingRequiresToken(t *testing.T) {
	t.Setenv("RELAY_CACHE_DIR", t.TempDir())
	s, err := NewServer("test-token", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/v1/agent/ping", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("got %d", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/agent/ping", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	ok, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer ok.Body.Close()
	if ok.StatusCode != http.StatusOK {
		t.Fatalf("ping status %d", ok.StatusCode)
	}
	var payload map[string]any
	if json.NewDecoder(ok.Body).Decode(&payload) != nil || payload["ok"] != true {
		t.Fatalf("unexpected ping payload: %+v", payload)
	}
}
