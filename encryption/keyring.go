// Package encryption seals the data the storage engine writes, with AES-256-GCM from the standard library.
package encryption

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
)

// KeySize is the length of a key in bytes.
const KeySize = 32

// The first bytes of everything Seal returns. The last one is the version of the format.
const magic = "JLTE\x01"

var (
	// ErrNotEncrypted means the data was not written by Seal.
	ErrNotEncrypted = errors.New("data is not encrypted")
	// ErrUnknownKey means the data needs a key that is not in the key ring.
	ErrUnknownKey = errors.New("encryption key is not in the key ring")
	// ErrDecrypt means the key is wrong, or the data was changed or moved.
	ErrDecrypt = errors.New("can't decrypt: wrong key, or the data was changed or moved")
)

// KeyRing holds the keys by ID. To rotate, make a new ring with one more key and make that one active.
// Keep the old keys: data written with them is not rewritten. Do not change a ring that is in use.
type KeyRing struct {
	// Active is the ID of the key that new data is written with.
	Active string
	// Keys maps an ID of 1 to 255 bytes to a random key of 32 bytes. The IDs are stored in the clear.
	Keys map[string][]byte
}

// Validate reports whether the ring can be used.
func (r *KeyRing) Validate() error {
	if r == nil {
		return errors.New("encryption key ring is nil")
	}
	for id, key := range r.Keys {
		if len(id) == 0 || len(id) > 255 {
			return errors.New("an encryption key ID needs 1 to 255 bytes")
		}
		if len(key) != KeySize {
			return fmt.Errorf("encryption key %q has %d bytes, it needs %d", id, len(key), KeySize)
		}
	}
	if _, ok := r.Keys[r.Active]; !ok {
		return fmt.Errorf("active encryption key %q: %w", r.Active, ErrUnknownKey)
	}
	return nil
}

// Format prints the key IDs only, so that a log line never holds a key.
func (r KeyRing) Format(f fmt.State, _ rune) {
	fmt.Fprintf(f, "KeyRing(active %q, %d keys)", r.Active, len(r.Keys))
}

func (r *KeyRing) aead(id string) (cipher.AEAD, error) {
	key, ok := r.Keys[id]
	if !ok {
		return nil, fmt.Errorf("key %q: %w", id, ErrUnknownKey)
	}
	if len(key) != KeySize {
		// AES would take 16 or 24 bytes too.
		return nil, fmt.Errorf("encryption key %q has %d bytes, it needs %d", id, len(key), KeySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Seal encrypts data with the active key. Open needs the same name, so data can't pass for other data.
func (r *KeyRing) Seal(data []byte, name string) ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	aead, err := r.aead(r.Active)
	if err != nil {
		return nil, err
	}
	n := len(r.Active)
	if n > 255 {
		return nil, fmt.Errorf("encryption key id is %d bytes, the limit is 255", n)
	}
	header := magic + string([]byte{byte(n)}) + r.Active
	// The AEAD from NewGCMWithRandomNonce makes its own nonce and takes nil here.
	return aead.Seal([]byte(header), nil, data, []byte(header+name)), nil // #nosec G407
}

// IsSealed reports whether data starts like what Seal returns. It does not need a key.
func IsSealed(data []byte) bool {
	return len(data) > len(magic) && string(data[:len(magic)]) == magic
}

// Open decrypts what Seal returned for the same name.
func (r *KeyRing) Open(sealed []byte, name string) ([]byte, error) {
	if !IsSealed(sealed) {
		return nil, ErrNotEncrypted
	}
	end := len(magic) + 1 + int(sealed[len(magic)])
	if len(sealed) < end {
		return nil, ErrDecrypt
	}
	header := string(sealed[:end])
	aead, err := r.aead(header[len(magic)+1:])
	if err != nil {
		return nil, err
	}
	data, err := aead.Open(nil, nil, sealed[end:], []byte(header+name))
	if err != nil {
		return nil, ErrDecrypt
	}
	return data, nil
}
