package filecrypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
)

const (
	KeySize    = 32
	chunkSize  = 64 * 1024
	tagSize    = 16
	headerSize = 27
	magic      = "OOENC1"
)

func NewKey() ([]byte, error) {
	key := make([]byte, KeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, nil
}

func EncodeKey(key []byte) string {
	return base64.RawURLEncoding.EncodeToString(key)
}

func DecodeKey(raw string) ([]byte, error) {
	key, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid key")
	}
	if len(key) != KeySize {
		return nil, fmt.Errorf("invalid key")
	}
	return key, nil
}

func EncryptedSize(plainSize int64) int64 {
	if plainSize < 0 {
		return 0
	}
	chunks := (plainSize + chunkSize - 1) / chunkSize
	if plainSize == 0 {
		chunks = 0
	}
	return headerSize + plainSize + chunks*tagSize
}

func LooksEncrypted(header []byte) bool {
	return len(header) >= len(magic) && string(header[:len(magic)]) == magic
}

func Encrypt(dst io.Writer, src io.Reader, key []byte, plainSize int64) error {
	aead, err := newAEAD(key)
	if err != nil {
		return err
	}
	if plainSize < 0 {
		return fmt.Errorf("invalid plaintext size")
	}
	noncePrefix := make([]byte, 8)
	if _, err := rand.Read(noncePrefix); err != nil {
		return err
	}
	header := make([]byte, headerSize)
	copy(header[:6], magic)
	header[6] = 1
	binary.BigEndian.PutUint32(header[7:11], chunkSize)
	binary.BigEndian.PutUint64(header[11:19], uint64(plainSize))
	copy(header[19:], noncePrefix)
	if _, err := dst.Write(header); err != nil {
		return err
	}

	buf := make([]byte, chunkSize)
	var written int64
	var index uint32
	for written < plainSize {
		want := chunkSize
		remain := plainSize - written
		if remain < int64(want) {
			want = int(remain)
		}
		n, err := io.ReadFull(src, buf[:want])
		if err != nil {
			return err
		}
		sealed := aead.Seal(nil, chunkNonce(noncePrefix, index), buf[:n], chunkAAD(index))
		if _, err := dst.Write(sealed); err != nil {
			return err
		}
		written += int64(n)
		index++
	}
	return nil
}

type Decryptor struct {
	src         io.ReaderAt
	aead        cipher.AEAD
	noncePrefix []byte
	plainSize   int64
	chunkSize   int
	offset      int64
	cacheIndex  int64
	cachePlain  []byte
}

func NewDecryptor(src io.ReaderAt, cipherSize int64, key []byte) (*Decryptor, error) {
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	if cipherSize < headerSize {
		return nil, fmt.Errorf("encrypted file is too small")
	}
	header := make([]byte, headerSize)
	if _, err := src.ReadAt(header, 0); err != nil {
		return nil, err
	}
	if !LooksEncrypted(header) || header[6] != 1 {
		return nil, fmt.Errorf("unsupported encrypted file")
	}
	cs := int(binary.BigEndian.Uint32(header[7:11]))
	if cs <= 0 || cs > 1024*1024 {
		return nil, fmt.Errorf("invalid chunk size")
	}
	plainSize := int64(binary.BigEndian.Uint64(header[11:19]))
	if plainSize < 0 || EncryptedSize(plainSize) != cipherSize {
		return nil, fmt.Errorf("encrypted file size mismatch")
	}
	noncePrefix := make([]byte, 8)
	copy(noncePrefix, header[19:])
	return &Decryptor{
		src:         src,
		aead:        aead,
		noncePrefix: noncePrefix,
		plainSize:   plainSize,
		chunkSize:   cs,
		cacheIndex:  -1,
	}, nil
}

func (d *Decryptor) Size() int64 {
	return d.plainSize
}

func (d *Decryptor) Read(p []byte) (int, error) {
	if d.offset >= d.plainSize {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	n := 0
	for n < len(p) && d.offset < d.plainSize {
		chunkIndex := d.offset / int64(d.chunkSize)
		plain, err := d.chunk(chunkIndex)
		if err != nil {
			return n, err
		}
		inner := int(d.offset % int64(d.chunkSize))
		copied := copy(p[n:], plain[inner:])
		n += copied
		d.offset += int64(copied)
	}
	if n == 0 {
		return 0, io.EOF
	}
	return n, nil
}

func (d *Decryptor) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = d.offset + offset
	case io.SeekEnd:
		next = d.plainSize + offset
	default:
		return 0, fmt.Errorf("invalid whence")
	}
	if next < 0 {
		return 0, fmt.Errorf("negative position")
	}
	d.offset = next
	return d.offset, nil
}

func (d *Decryptor) chunk(index int64) ([]byte, error) {
	if d.cacheIndex == index && d.cachePlain != nil {
		return d.cachePlain, nil
	}
	start := index * int64(d.chunkSize)
	plainLen := int64(d.chunkSize)
	if remain := d.plainSize - start; remain < plainLen {
		plainLen = remain
	}
	if plainLen <= 0 {
		return nil, io.EOF
	}
	cipherOff := int64(headerSize) + index*int64(d.chunkSize+tagSize)
	sealed := make([]byte, plainLen+tagSize)
	if _, err := d.src.ReadAt(sealed, cipherOff); err != nil {
		return nil, err
	}
	plain, err := d.aead.Open(nil, chunkNonce(d.noncePrefix, uint32(index)), sealed, chunkAAD(uint32(index)))
	if err != nil {
		return nil, fmt.Errorf("decrypt failed")
	}
	d.cacheIndex = index
	d.cachePlain = plain
	return plain, nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("invalid key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func chunkNonce(prefix []byte, index uint32) []byte {
	nonce := make([]byte, 12)
	copy(nonce, prefix)
	binary.BigEndian.PutUint32(nonce[8:], index)
	return nonce
}

func chunkAAD(index uint32) []byte {
	var aad [4]byte
	binary.BigEndian.PutUint32(aad[:], index)
	return aad[:]
}
