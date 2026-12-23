package filecrypt

import (
	"bytes"
	"io"
	"testing"
)

func TestEncryptDecryptRoundTripAndRange(t *testing.T) {
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	plain := bytes.Repeat([]byte("office-online-chunk-"), 8000)
	var cipherBuf bytes.Buffer
	if err := Encrypt(&cipherBuf, bytes.NewReader(plain), key, int64(len(plain))); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(cipherBuf.Bytes(), []byte("office-online-chunk-")) {
		t.Fatal("ciphertext still contains plaintext")
	}
	if int64(cipherBuf.Len()) != EncryptedSize(int64(len(plain))) {
		t.Fatalf("cipher size %d, want %d", cipherBuf.Len(), EncryptedSize(int64(len(plain))))
	}

	dec, err := NewDecryptor(bytes.NewReader(cipherBuf.Bytes()), int64(cipherBuf.Len()), key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(dec)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatal("round trip mismatch")
	}

	if _, err := dec.Seek(100, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	part := make([]byte, 50)
	if _, err := io.ReadFull(dec, part); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(part, plain[100:150]) {
		t.Fatal("range read mismatch")
	}
}

func TestWrongKeyFails(t *testing.T) {
	key, _ := NewKey()
	other, _ := NewKey()
	plain := []byte("secret-docx")
	var cipherBuf bytes.Buffer
	if err := Encrypt(&cipherBuf, bytes.NewReader(plain), key, int64(len(plain))); err != nil {
		t.Fatal(err)
	}
	dec, err := NewDecryptor(bytes.NewReader(cipherBuf.Bytes()), int64(cipherBuf.Len()), other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(dec); err == nil {
		t.Fatal("expected decrypt failure")
	}
}
