package officeapp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHistoryAddAndList(t *testing.T) {
	dir := t.TempDir()
	store := newHistoryStore(dir)
	store.Add("1000", "/vol1/docs/a.docx", "文档/a.docx")
	store.Add("1000", "/vol1/docs/b.docx", "文档/b.docx")
	store.Add("1000", "/vol1/docs/a.docx", "文档/a.docx")
	items := store.List("1000")
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	if items[0].Path != "/vol1/docs/a.docx" {
		t.Fatalf("latest item should be a.docx, got %s", items[0].Path)
	}
	if _, err := os.Stat(filepath.Join(dir, "history", "1000.json")); err != nil {
		t.Fatal(err)
	}
	store.Clear("1000")
	if len(store.List("1000")) != 0 {
		t.Fatal("history should be empty after clear")
	}
}
