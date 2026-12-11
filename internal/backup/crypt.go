// Package backup is the encrypted container for Streamly backups: a
// passphrase-derived key (scrypt) and AES-256-GCM over 1 MiB chunks, so
// archives of any size stream in and out without being held in memory.
//
// Layout:
//
//	magic "STRMLYBK" | version (1) | log2(N) (1) | salt (16) | nonce prefix (8)
//	then chunks: length (4, big endian) | sealed chunk
//
// Each chunk's nonce is the prefix plus a 4-byte counter, and its additional
// data is the header plus a "last chunk" flag, so chunks can't be reordered,
// dropped, or the file cut short without the reader noticing.
package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/scrypt"
)

const (
	magic     = "STRMLYBK"
	version   = 1
	chunkSize = 1 << 20
	headerLen = 8 + 1 + 1 + 16 + 8
	// logN is scrypt's cost: 2^15 takes ~100 ms and 32 MiB, per backup.
	logN = 15
)

var (
	ErrNotBackup     = errors.New("this isn't a Streamly backup file")
	ErrWrongPassword = errors.New("wrong passphrase, or the file is damaged")
	ErrTruncated     = errors.New("the backup file is incomplete")
)

func deriveKey(pass string, salt []byte, n int) ([]byte, error) {
	if pass == "" {
		return nil, errors.New("a passphrase is required")
	}
	return scrypt.Key([]byte(pass), salt, 1<<n, 8, 1, 32)
}

func gcmFor(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Writer encrypts everything written to it. Close writes the final chunk;
// a file without it is rejected as truncated.
type Writer struct {
	w       io.Writer
	aead    cipher.AEAD
	header  []byte
	prefix  []byte
	counter uint32
	buf     []byte
	closed  bool
}

func NewWriter(w io.Writer, passphrase string) (*Writer, error) {
	salt := make([]byte, 16)
	prefix := make([]byte, 8)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	if _, err := rand.Read(prefix); err != nil {
		return nil, err
	}
	key, err := deriveKey(passphrase, salt, logN)
	if err != nil {
		return nil, err
	}
	aead, err := gcmFor(key)
	if err != nil {
		return nil, err
	}
	header := make([]byte, 0, headerLen)
	header = append(header, magic...)
	header = append(header, version, logN)
	header = append(header, salt...)
	header = append(header, prefix...)
	if _, err := w.Write(header); err != nil {
		return nil, err
	}
	return &Writer{w: w, aead: aead, header: header, prefix: prefix, buf: make([]byte, 0, chunkSize)}, nil
}

func (w *Writer) nonce() []byte {
	n := make([]byte, 12)
	copy(n, w.prefix)
	binary.BigEndian.PutUint32(n[8:], w.counter)
	return n
}

func (w *Writer) seal(last bool) error {
	if w.counter == ^uint32(0) {
		return errors.New("backup too large")
	}
	ad := append(append([]byte{}, w.header...), boolByte(last))
	sealed := w.aead.Seal(nil, w.nonce(), w.buf, ad)
	w.counter++
	w.buf = w.buf[:0]
	var l [4]byte
	binary.BigEndian.PutUint32(l[:], uint32(len(sealed)))
	if _, err := w.w.Write(l[:]); err != nil {
		return err
	}
	_, err := w.w.Write(sealed)
	return err
}

func (w *Writer) Write(p []byte) (int, error) {
	if w.closed {
		return 0, errors.New("write after close")
	}
	n := 0
	for len(p) > 0 {
		k := min(chunkSize-len(w.buf), len(p))
		w.buf = append(w.buf, p[:k]...)
		p, n = p[k:], n+k
		if len(w.buf) == chunkSize {
			if err := w.seal(false); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

// Close seals the last chunk (possibly empty).
func (w *Writer) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	return w.seal(true)
}

func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// Reader decrypts a backup. Read returns ErrWrongPassword when a chunk
// doesn't authenticate and ErrTruncated when the final chunk is missing.
type Reader struct {
	r       io.Reader
	aead    cipher.AEAD
	header  []byte
	prefix  []byte
	counter uint32
	plain   []byte
	done    bool
}

func NewReader(r io.Reader, passphrase string) (*Reader, error) {
	header := make([]byte, headerLen)
	if _, err := io.ReadFull(r, header); err != nil || !bytes.Equal(header[:8], []byte(magic)) {
		return nil, ErrNotBackup
	}
	if header[8] != version {
		return nil, fmt.Errorf("backup format %d is newer than this Streamly; update first", header[8])
	}
	n := int(header[9])
	if n < 10 || n > 22 {
		return nil, ErrNotBackup
	}
	key, err := deriveKey(passphrase, header[10:26], n)
	if err != nil {
		return nil, err
	}
	aead, err := gcmFor(key)
	if err != nil {
		return nil, err
	}
	rd := &Reader{r: r, aead: aead, header: header, prefix: header[26:34]}
	// Authenticate the first chunk now, so a wrong passphrase fails here.
	if err := rd.next(); err != nil {
		return nil, err
	}
	return rd, nil
}

func (r *Reader) next() error {
	var l [4]byte
	if _, err := io.ReadFull(r.r, l[:]); err != nil {
		return ErrTruncated
	}
	size := binary.BigEndian.Uint32(l[:])
	if size > chunkSize+uint32(r.aead.Overhead()) {
		return ErrWrongPassword
	}
	sealed := make([]byte, size)
	if _, err := io.ReadFull(r.r, sealed); err != nil {
		return ErrTruncated
	}
	nonce := make([]byte, 12)
	copy(nonce, r.prefix)
	binary.BigEndian.PutUint32(nonce[8:], r.counter)
	for _, last := range []bool{false, true} {
		ad := append(append([]byte{}, r.header...), boolByte(last))
		if plain, err := r.aead.Open(nil, nonce, sealed, ad); err == nil {
			r.counter++
			r.plain, r.done = plain, last
			return nil
		}
	}
	return ErrWrongPassword
}

func (r *Reader) Read(p []byte) (int, error) {
	for len(r.plain) == 0 {
		if r.done {
			return 0, io.EOF
		}
		if err := r.next(); err != nil {
			return 0, err
		}
	}
	n := copy(p, r.plain)
	r.plain = r.plain[n:]
	return n, nil
}
