package fs

import (
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	log "log/slog"
	"os"
	"path/filepath"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/encryption"
	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

// encryptedBlobStore encrypts blobs on their way to another blob store.
type encryptedBlobStore struct {
	sop.BlobStore
	keys *encryption.KeyRing
}

// NewEncryptedBlobStore wraps a blob store so that it only ever gets encrypted blobs. Each one is bound to its ID.
func NewEncryptedBlobStore(store sop.BlobStore, keys *encryption.KeyRing) sop.BlobStore {
	return &encryptedBlobStore{BlobStore: store, keys: keys}
}

// EncryptsAtRest marks the store, see common.Transaction.EncryptsAtRest.
func (*encryptedBlobStore) EncryptsAtRest() {}

func sealedBlobName(id sop.UUID) string { return "joltrin blob " + id.String() }

func (b *encryptedBlobStore) GetOne(ctx context.Context, blobTable string, blobID sop.UUID) ([]byte, error) {
	sealed, err := b.BlobStore.GetOne(ctx, blobTable, blobID)
	if err != nil {
		return nil, err
	}
	data, err := b.keys.Open(sealed, sealedBlobName(blobID))
	if err != nil {
		return nil, fmt.Errorf("blob %s: %w", blobID, err)
	}
	return data, nil
}

func (b *encryptedBlobStore) Add(ctx context.Context, blobs []sop.BlobsPayload[sop.KeyValuePair[sop.UUID, []byte]]) error {
	sealed, err := b.seal(blobs)
	if err != nil {
		return err
	}
	return b.BlobStore.Add(ctx, sealed)
}

func (b *encryptedBlobStore) Update(ctx context.Context, blobs []sop.BlobsPayload[sop.KeyValuePair[sop.UUID, []byte]]) error {
	sealed, err := b.seal(blobs)
	if err != nil {
		return err
	}
	return b.BlobStore.Update(ctx, sealed)
}

// seal returns a copy. The caller still uses its own blobs.
func (b *encryptedBlobStore) seal(stores []sop.BlobsPayload[sop.KeyValuePair[sop.UUID, []byte]]) ([]sop.BlobsPayload[sop.KeyValuePair[sop.UUID, []byte]], error) {
	sealed := make([]sop.BlobsPayload[sop.KeyValuePair[sop.UUID, []byte]], len(stores))
	for i, store := range stores {
		sealed[i].BlobTable = store.BlobTable
		sealed[i].Blobs = make([]sop.KeyValuePair[sop.UUID, []byte], len(store.Blobs))
		for ii, blob := range store.Blobs {
			data, err := b.keys.Seal(blob.Value, sealedBlobName(blob.Key))
			if err != nil {
				return nil, fmt.Errorf("blob %s: %w", blob.Key, err)
			}
			sealed[i].Blobs[ii] = sop.KeyValuePair[sop.UUID, []byte]{Key: blob.Key, Value: data}
		}
	}
	return sealed, nil
}

const (
	// EncryptionMarkerFilename is in each stores folder of an encrypted database. It holds a known text,
	// encrypted with the first key, so that a missing or wrong key is found before anything is read or written.
	EncryptionMarkerFilename = "encryption.check"
	encryptionMarkerText     = "joltrin database"
)

// CheckEncryption returns an error unless keys fit the database in the stores folders: the right keys
// for an encrypted one, nil for one that is not. A new database becomes encrypted when keys is not nil.
func CheckEncryption(storesFolders []string, keys *encryption.KeyRing) error {
	if keys != nil {
		if err := keys.Validate(); err != nil {
			return err
		}
		if len(storesFolders) == 0 || storesFolders[0] == "" {
			return errors.New("encryption needs a stores folder")
		}
	}
	var without []string
	var readErr error
	verified, hasStores := false, false
	for _, folder := range storesFolders {
		if folder == "" {
			continue
		}
		sealed, err := pathsafety.ReadFile(filepath.Join(folder, EncryptionMarkerFilename))
		if errors.Is(err, iofs.ErrNotExist) {
			without = append(without, folder)
			if _, err := os.Stat(filepath.Join(folder, storeListFilename)); err == nil {
				hasStores = true
			}
			continue
		}
		if err != nil {
			// Can be a failed drive. The marker in the other folder decides.
			readErr = err
			continue
		}
		if keys == nil {
			return fmt.Errorf("the database in %s is encrypted, set Encryption in the options", folder)
		}
		if text, err := keys.Open(sealed, EncryptionMarkerFilename); err != nil {
			return fmt.Errorf("the encryption keys do not fit the database in %s: %w", folder, err)
		} else if string(text) != encryptionMarkerText {
			return fmt.Errorf("%s in %s is not valid", EncryptionMarkerFilename, folder)
		}
		verified = true
	}
	if keys == nil {
		return nil
	}
	if !verified {
		if readErr != nil {
			return readErr
		}
		if hasStores {
			return fmt.Errorf("the database in %s has stores that are not encrypted, encryption needs a new database", storesFolders[0])
		}
	}
	for _, folder := range without {
		if err := writeEncryptionMarker(folder, keys); err != nil {
			if !verified {
				return err
			}
			log.Warn(fmt.Sprintf("can't write %s: %v", EncryptionMarkerFilename, err))
		}
	}
	return nil
}

func writeEncryptionMarker(folder string, keys *encryption.KeyRing) error {
	sealed, err := keys.Seal([]byte(encryptionMarkerText), EncryptionMarkerFilename)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(folder, permission); err != nil {
		return err
	}
	// Others can open the database at the same time, so the file has to appear in one piece.
	f, err := os.CreateTemp(folder, EncryptionMarkerFilename+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(sealed)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(folder, EncryptionMarkerFilename))
}
