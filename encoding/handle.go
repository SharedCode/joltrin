package encoding

import (
	"encoding/binary"
	"fmt"

	"github.com/sharedcode/joltrin/v5"
)

// Where each field sits in an encoded Handle. This is the on-disk format of the registry: do not change it.
const (
	logicalIDAt   = 0
	physicalIDAAt = 16
	physicalIDBAt = 32
	activeIDBAt   = 48
	versionAt     = 49
	timestampAt   = 53
	deletedAt     = 61
)

// Does not compile if the last field and sop.HandleSizeInBytes stop matching.
var _ [sop.HandleSizeInBytes]byte = [deletedAt + 1]byte{}

// HandleEncoder encodes and decodes sop.Handle values to and from compact byte representations.
type HandleEncoder struct{}

// NewHandleMarshaler returns a new HandleEncoder.
func NewHandleMarshaler() *HandleEncoder {
	return &HandleEncoder{}
}

// Marshal appends the encoded Handle to buffer and returns the extended slice.
func (he HandleEncoder) Marshal(v sop.Handle, buffer []byte) ([]byte, error) {
	buffer = append(buffer, v.LogicalID[:]...)
	buffer = append(buffer, v.PhysicalIDA[:]...)
	buffer = append(buffer, v.PhysicalIDB[:]...)
	buffer = append(buffer, boolByte(v.IsActiveIDB))
	buffer = binary.LittleEndian.AppendUint32(buffer, uint32(v.Version))
	buffer = binary.LittleEndian.AppendUint64(buffer, uint64(v.WorkInProgressTimestamp))
	return append(buffer, boolByte(v.IsDeleted)), nil
}

// Unmarshal decodes data into the target Handle, overwriting every field.
func (he HandleEncoder) Unmarshal(data []byte, target *sop.Handle) error {
	if len(data) < sop.HandleSizeInBytes {
		return fmt.Errorf("handle needs %d bytes, got %d", sop.HandleSizeInBytes, len(data))
	}
	*target = sop.Handle{
		LogicalID:               sop.UUID(data[logicalIDAt:physicalIDAAt]),
		PhysicalIDA:             sop.UUID(data[physicalIDAAt:physicalIDBAt]),
		PhysicalIDB:             sop.UUID(data[physicalIDBAt:activeIDBAt]),
		IsActiveIDB:             data[activeIDBAt] == 1,
		Version:                 int32(binary.LittleEndian.Uint32(data[versionAt:])),
		WorkInProgressTimestamp: int64(binary.LittleEndian.Uint64(data[timestampAt:])),
		IsDeleted:               data[deletedAt] == 1,
	}
	return nil
}

// UnmarshalLogicalID decodes only the logical UUID from an encoded Handle buffer.
func (he HandleEncoder) UnmarshalLogicalID(data []byte) (sop.UUID, error) {
	if len(data) < physicalIDAAt {
		return sop.NilUUID, fmt.Errorf("logical ID needs %d bytes, got %d", physicalIDAAt, len(data))
	}
	return sop.UUID(data[:physicalIDAAt]), nil
}

func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}
