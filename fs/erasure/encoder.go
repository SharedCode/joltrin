// Package erasure implements Reed-Solomon erasure coding helpers used by the filesystem
// backend to add resiliency for stored blobs.

// The encoder encodes a simple file into a number of shards.
// To reverse the process see "decoder.go"
package erasure

import (
	"crypto/sha256"
	"fmt"

	"github.com/klauspost/reedsolomon"
)

type Erasure struct {
	DataShardsCount   int
	ParityShardsCount int
	encoder           reedsolomon.Encoder
}

const (
	// MetaDataSize is 1 byte + checksum(16 bytes) = 17 bytes.
	MetaDataSize = 17
)

// NewErasure instantiates an erasure encoder.
func NewErasure(dataShards int, parityShards int) (*Erasure, error) {
	if dataShards > 256 || parityShards > 256 || dataShards > 256-parityShards {
		return nil, fmt.Errorf("sum of data and parity shards cannot exceed 256")
	}
	enc, err := reedsolomon.New(dataShards, parityShards)
	if err != nil {
		return nil, err
	}
	return &Erasure{
		DataShardsCount:   dataShards,
		ParityShardsCount: parityShards,
		encoder:           enc,
	}, nil
}

// Encode erasure encodes data into a given set of data & parity shards & returns it,
// or an error if there is an error encountered.
func (e *Erasure) Encode(data []byte) ([][]byte, error) {

	// Create encoding matrix.

	// Split the file into equally sized shards.
	shards, err := e.encoder.Split(data)
	if err != nil {
		return nil, err
	}

	// Encode parity
	err = e.encoder.Encode(shards)
	if err != nil {
		return nil, err
	}

	return shards, nil
}

// ComputeShardMetadata returns a given shard's (computed) metadata.
// dataSize specifies the known data size,
// shardIndex is the index of the shard we need to compute metadata of.
func (e *Erasure) ComputeShardMetadata(dataSize int, shards [][]byte, shardIndex int) []byte {
	checksum := sha256.Sum256(shards[shardIndex])
	// Keep the 17-byte header so existing readers can locate the shard payload.
	r := make([]byte, MetaDataSize)
	// Add the last shard stuffed zeroes count as 1st byte.
	if padding := e.DataShardsCount - dataSize%e.DataShardsCount; padding > 0 && padding < e.DataShardsCount && padding <= 255 {
		r[0] = byte(padding)
	}
	// Keep the first 16 bytes of the SHA-256 sum. They fill the 16 checksum bytes
	// the metadata already reserves (the old MD5 sum was also 16 bytes), so the
	// shard metadata size and layout do not change. This detects corruption. It
	// does not authenticate the data.
	copy(r[1:], checksum[:MetaDataSize-1])

	return r
}
