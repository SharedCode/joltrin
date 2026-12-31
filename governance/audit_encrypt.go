package governance

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

// ErrAuditDecrypt is returned for a line that is not encrypted, names an
// unknown key, or fails authentication.
var ErrAuditDecrypt = errors.New("governance: audit record could not be decrypted")

// AuditKeyring holds AES-256 keys by ID. New records use Active. Keep retired
// keys in Keys, or the records written under them can no longer be read.
//
// Joltrin does not store or fetch these keys. Load them from a secret manager or
// unwrap them with a KMS key, and do not keep them beside the log.
type AuditKeyring struct {
	Active string
	Keys   map[string][]byte
}

const sealedAuditVersion = 1

type sealedAuditLine struct {
	Version int    `json:"v"`
	KeyID   string `json:"kid"`
	Data    []byte `json:"data"` // nonce, ciphertext and tag
}

func (k *AuditKeyring) aead(id string) (cipher.AEAD, error) {
	key, ok := k.Keys[id]
	if !ok || len(key) != 32 {
		return nil, fmt.Errorf("governance: audit key %q is missing or is not 32 bytes", id)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	// The nonce is drawn from crypto/rand inside Seal and prefixed to the output.
	return cipher.NewGCMWithRandomNonce(block)
}

func sealedAuditAAD(id string) []byte {
	return fmt.Appendf(nil, "joltrin/audit/v%d/%s", sealedAuditVersion, id)
}

func (k *AuditKeyring) seal(plain []byte) ([]byte, error) {
	a, err := k.aead(k.Active)
	if err != nil {
		return nil, err
	}
	// #nosec G407 -- the nonce argument must be nil: NewGCMWithRandomNonce draws it.
	return json.Marshal(sealedAuditLine{sealedAuditVersion, k.Active, a.Seal(nil, nil, plain, sealedAuditAAD(k.Active))})
}

func (k *AuditKeyring) open(line []byte) ([]byte, error) {
	var s sealedAuditLine
	if err := json.Unmarshal(line, &s); err != nil || s.Version != sealedAuditVersion {
		return nil, ErrAuditDecrypt
	}
	a, err := k.aead(s.KeyID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAuditDecrypt, err)
	}
	plain, err := a.Open(nil, nil, s.Data, sealedAuditAAD(s.KeyID))
	if err != nil {
		return nil, ErrAuditDecrypt
	}
	return plain, nil
}

// OpenEncryptedFileAuditRecorder is OpenFileAuditRecorderAnchored with every
// line encrypted with AES-256-GCM. It refuses a plaintext log; convert one with
// EncryptAuditLog first. Events held in memory, and anything a RedactingSink
// did not mask, are not protected by this.
//
// One key should not encrypt more than about 2^32 records, the limit for random
// GCM nonces. Set a new Active key well before that.
//
// This is AES-256, not a FIPS 140-3 claim. That depends on the Go cryptographic
// module version, build settings and operating environment you run.
func OpenEncryptedFileAuditRecorder(path string, signer AuditSigner, anchorHash string, keys AuditKeyring) (*FileAuditRecorder, error) {
	if _, err := keys.aead(keys.Active); err != nil {
		return nil, err
	}
	return openFileAuditRecorder(path, signer, anchorHash, &keys)
}

// EncryptAuditLog writes an encrypted copy of the plaintext audit log at src to
// dst, which must not exist. It verifies the chain first and leaves src alone.
func EncryptAuditLog(src, dst string, keys AuditKeyring) error {
	if _, err := keys.aead(keys.Active); err != nil {
		return err
	}
	if _, err := os.Stat(src); err != nil {
		return err
	}
	rec, err := OpenFileAuditRecorder(src, nil) // verifies the chain
	if err != nil {
		return err
	}
	if err := rec.Close(); err != nil {
		return err
	}
	in, err := pathsafety.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := pathsafety.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() && err == nil {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var line []byte
		if line, err = keys.seal(sc.Bytes()); err == nil {
			_, err = out.Write(append(line, '\n'))
		}
	}
	err = errors.Join(err, sc.Err(), out.Sync(), out.Close())
	if err != nil {
		os.Remove(dst)
	}
	return err
}
