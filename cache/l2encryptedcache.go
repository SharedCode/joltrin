package cache

import (
	"context"
	"fmt"
	"time"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/encoding"
	"github.com/sharedcode/joltrin/v5/encryption"
)

// l2EncryptedCache encrypts nodes and values on their way to another L2 cache, since Redis can save
// what it holds to disk. The rest passes as it is: locks, and cache entries that have IDs only.
type l2EncryptedCache struct {
	sop.L2Cache
	keys *encryption.KeyRing
	l1   *L1Cache
}

// NewL2EncryptedCache wraps an L2 cache so that it only gets encrypted B-tree nodes and values.
// It comes with an L1 cache of its own, because the global one writes to the L2 cache that is not wrapped.
func NewL2EncryptedCache(l2c sop.L2Cache, keys *encryption.KeyRing) sop.L2Cache {
	c := &l2EncryptedCache{L2Cache: l2c, keys: keys}
	minCapacity, maxCapacity := defaultL1Capacities(l2c)
	c.l1 = NewL1Cache(c, minCapacity, maxCapacity)
	return c
}

// EncryptsAtRest marks the cache, see common.Transaction.EncryptsAtRest.
func (*l2EncryptedCache) EncryptsAtRest() {}

// hasUserData tells if key is the one of a node (N and its ID) or of a value (V and its ID).
func hasUserData(key string) bool {
	if len(key) == 0 || (key[0] != 'N' && key[0] != 'V') {
		return false
	}
	_, err := sop.ParseUUID(key[1:])
	return err == nil
}

func sealedCacheName(key string) string { return "joltrin cache " + key }

func (c *l2EncryptedCache) SetStruct(ctx context.Context, key string, value any, expiration time.Duration) error {
	if !hasUserData(key) {
		return c.L2Cache.SetStruct(ctx, key, value, expiration)
	}
	data, err := encoding.DefaultMarshaler.Marshal(value)
	if err != nil {
		return err
	}
	sealed, err := c.keys.Seal(data, sealedCacheName(key))
	if err != nil {
		return err
	}
	return c.L2Cache.SetStruct(ctx, key, sealed, expiration)
}

func (c *l2EncryptedCache) SetStructs(ctx context.Context, keys []string, values []any, expiration time.Duration) error {
	if !anyHasUserData(keys) {
		return c.L2Cache.SetStructs(ctx, keys, values, expiration)
	}
	if len(keys) != len(values) {
		return fmt.Errorf("keys and values length mismatch")
	}
	for i := range keys {
		if err := c.SetStruct(ctx, keys[i], values[i], expiration); err != nil {
			return err
		}
	}
	return nil
}

func (c *l2EncryptedCache) GetStruct(ctx context.Context, key string, target any) (bool, error) {
	if !hasUserData(key) {
		return c.L2Cache.GetStruct(ctx, key, target)
	}
	var sealed []byte
	if found, err := c.L2Cache.GetStruct(ctx, key, &sealed); !found || err != nil {
		return false, err
	}
	return c.open(key, sealed, target)
}

func (c *l2EncryptedCache) GetStructEx(ctx context.Context, key string, target any, expiration time.Duration) (bool, error) {
	if !hasUserData(key) {
		return c.L2Cache.GetStructEx(ctx, key, target, expiration)
	}
	var sealed []byte
	if found, err := c.L2Cache.GetStructEx(ctx, key, &sealed, expiration); !found || err != nil {
		return false, err
	}
	return c.open(key, sealed, target)
}

func (c *l2EncryptedCache) GetStructs(ctx context.Context, keys []string, targets []any, expiration time.Duration) ([]bool, error) {
	if !anyHasUserData(keys) {
		return c.L2Cache.GetStructs(ctx, keys, targets, expiration)
	}
	if len(keys) != len(targets) {
		return nil, fmt.Errorf("keys and targets length mismatch")
	}
	found := make([]bool, len(keys))
	for i := range keys {
		var err error
		if expiration > 0 {
			found[i], err = c.GetStructEx(ctx, keys[i], targets[i], expiration)
		} else {
			found[i], err = c.GetStruct(ctx, keys[i], targets[i])
		}
		if err != nil {
			return nil, err
		}
	}
	return found, nil
}

func (c *l2EncryptedCache) open(key string, sealed []byte, target any) (bool, error) {
	data, err := c.keys.Open(sealed, sealedCacheName(key))
	if err != nil {
		return false, fmt.Errorf("cache entry %s: %w", key, err)
	}
	if err := encoding.DefaultMarshaler.Unmarshal(data, target); err != nil {
		return false, err
	}
	return true, nil
}

func anyHasUserData(keys []string) bool {
	for _, key := range keys {
		if hasUserData(key) {
			return true
		}
	}
	return false
}
