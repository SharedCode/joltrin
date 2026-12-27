package encoding

import (
	"encoding/hex"
	"testing"

	"github.com/sharedcode/joltrin/v5"
)

// Bytes written by the encoder before it was rewritten. Registry files on disk
// look like this, so if this test fails the change breaks existing databases.
const handleOnDisk = "0102030405060708090a0b0c0d0e0f10" +
	"2122232425262728292a2b2c2d2e2f30" +
	"4142434445464748494a4b4c4d4e4f50" +
	"01" + "feffffff" + "0807060504030201" + "01"

func handleFromDisk() sop.Handle {
	h := sop.Handle{IsActiveIDB: true, Version: -2, WorkInProgressTimestamp: 0x0102030405060708, IsDeleted: true}
	for i := range 16 {
		h.LogicalID[i] = byte(i + 0x01)
		h.PhysicalIDA[i] = byte(i + 0x21)
		h.PhysicalIDB[i] = byte(i + 0x41)
	}
	return h
}

func TestHandleFormatOnDiskDoesNotChange(t *testing.T) {
	m := NewHandleMarshaler()
	data, err := m.Marshal(handleFromDisk(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(data); got != handleOnDisk {
		t.Errorf("wrote %s\nwant  %s", got, handleOnDisk)
	}
	if len(data) != sop.HandleSizeInBytes {
		t.Errorf("%d bytes, want %d", len(data), sop.HandleSizeInBytes)
	}

	old, _ := hex.DecodeString(handleOnDisk)
	var h sop.Handle
	if err := m.Unmarshal(old, &h); err != nil || h != handleFromDisk() {
		t.Errorf("read %+v, %v", h, err)
	}
	if id, err := m.UnmarshalLogicalID(old); err != nil || id != handleFromDisk().LogicalID {
		t.Errorf("read logical ID %s, %v", id, err)
	}
}

func TestUnmarshalClearsFlagsOfAReusedHandle(t *testing.T) {
	m := NewHandleMarshaler()
	data, _ := m.Marshal(sop.Handle{}, nil)
	h := handleFromDisk()
	if err := m.Unmarshal(data, &h); err != nil || h != (sop.Handle{}) {
		t.Errorf("got %+v, %v", h, err)
	}
}

func TestShortHandleIsAnErrorNotACrash(t *testing.T) {
	m := NewHandleMarshaler()
	data, _ := hex.DecodeString(handleOnDisk)
	for n := range len(data) {
		var h sop.Handle
		if err := m.Unmarshal(data[:n], &h); err == nil {
			t.Errorf("%d bytes: no error", n)
		}
		if _, err := m.UnmarshalLogicalID(data[:n]); (err == nil) != (n >= 16) {
			t.Errorf("logical ID from %d bytes: %v", n, err)
		}
	}
}

func FuzzHandleRoundTrip(f *testing.F) {
	data, _ := hex.DecodeString(handleOnDisk)
	f.Add(data)
	f.Fuzz(func(t *testing.T, data []byte) {
		m := NewHandleMarshaler()
		var h, again sop.Handle
		if m.Unmarshal(data, &h) != nil {
			return
		}
		out, err := m.Marshal(h, nil)
		if err != nil || m.Unmarshal(out, &again) != nil || h != again {
			t.Errorf("%x became %x", data, out)
		}
	})
}

func TestDecodedHandleDoesNotShareTheBuffer(t *testing.T) {
	m := NewHandleMarshaler()
	data, _ := hex.DecodeString(handleOnDisk)
	var h sop.Handle
	if err := m.Unmarshal(data, &h); err != nil {
		t.Fatal(err)
	}
	id, err := m.UnmarshalLogicalID(data)
	if err != nil {
		t.Fatal(err)
	}
	clear(data)
	if h != handleFromDisk() || id != h.LogicalID {
		t.Errorf("changed with the buffer: %+v, %s", h, id)
	}
}
