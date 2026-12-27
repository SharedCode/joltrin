package btree

import (
	"encoding/json"
	"testing"

	"github.com/sharedcode/joltrin/v5"
)

// How a node is stored on disk. If this test fails, the change breaks existing databases.
const nodeOnDisk = `{"ID":"01000000-0000-0000-0000-000000000000","ParentID":"02000000-0000-0000-0000-000000000000",` +
	`"Slots":[{"ID":"03000000-0000-0000-0000-000000000000","Key":1,"Value":"one","Version":4},` +
	`{"ID":"04000000-0000-0000-0000-000000000000","Key":2,"Version":5,"ValueNeedsFetch":true}],` +
	`"Count":2,"Version":7,"ChildrenIDs":["05000000-0000-0000-0000-000000000000","06000000-0000-0000-0000-000000000000"]}`

func nodeFromDisk() *Node[int, string] {
	one := "one"
	n := newNode[int, string](4)
	n.ID, n.ParentID, n.Count, n.Version = sop.UUID{1}, sop.UUID{2}, 2, 7
	n.Slots[0] = Item[int, string]{ID: sop.UUID{3}, Key: 1, Value: &one, Version: 4}
	n.Slots[1] = Item[int, string]{ID: sop.UUID{4}, Key: 2, Version: 5, ValueNeedsFetch: true}
	n.ChildrenIDs = []sop.UUID{{5}, {6}}
	return n
}

func TestNodeFormatOnDiskDoesNotChange(t *testing.T) {
	data, err := json.Marshal(nodeFromDisk())
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != nodeOnDisk {
		t.Errorf("wrote %s\nwant  %s", data, nodeOnDisk)
	}

	n := newNode[int, string](4)
	if err := json.Unmarshal([]byte(nodeOnDisk), n); err != nil {
		t.Fatal(err)
	}
	if len(n.Slots) != 4 {
		t.Errorf("%d slots, want room for 4", len(n.Slots))
	}
	// Reading leaves empty places after the last child, so an insert has room. Drop them to compare.
	for _, id := range n.ChildrenIDs[2:] {
		if !id.IsNil() {
			t.Errorf("unexpected child %s", id)
		}
	}
	n.ChildrenIDs = n.ChildrenIDs[:2]
	if again, err := json.Marshal(n); err != nil || string(again) != nodeOnDisk {
		t.Errorf("after reading: %s, %v", again, err)
	}
	if err := json.Unmarshal([]byte(`{"Slots":1}`), n); err == nil {
		t.Error("a broken node was read without an error")
	}
}

func TestCloneDoesNotShareSlotsOrChildren(t *testing.T) {
	n := nodeFromDisk()
	clone := n.Clone()
	n.Slots[0].Key, n.ChildrenIDs[0], n.Version = 99, sop.UUID{99}, 99
	if got, err := json.Marshal(clone); err != nil || string(got) != nodeOnDisk {
		t.Errorf("clone changed with the node: %s, %v", got, err)
	}
	if m := clone.CloneMetaData(); m.GetID() != clone.ID || m.GetVersion() != 7 {
		t.Errorf("metadata clone: %v %d", m.GetID(), m.GetVersion())
	}

	used := newNode[int, string](8)
	used.ChildrenIDs = make([]sop.UUID, 3)
	if !clone.CopyTo(used) {
		t.Fatal("not copied")
	}
	if got, _ := json.Marshal(used); string(got) != nodeOnDisk {
		t.Errorf("copy into a used node: %s", got)
	}
	if (&Node[int, string]{}).CopyTo(used); used.Slots != nil || used.ChildrenIDs != nil {
		t.Error("copy of an empty node kept old slots or children")
	}
	var none *Node[int, string]
	if none.Clone() != nil || clone.CopyTo(nil) || clone.CopyTo("not a node") || clone.CopyTo(none) {
		t.Error("copied from or to something that is not a node")
	}
}
