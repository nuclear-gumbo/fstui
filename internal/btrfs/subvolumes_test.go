// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"encoding/binary"
	"testing"
	"time"
)

// A root item laid out as struct btrfs_root_item is: each field read at
// its offset, little-endian.
func TestDecodeRootItem(t *testing.T) {
	b := make([]byte, rootItemSize)
	le := binary.LittleEndian
	le.PutUint64(b[offGeneration:], 42)
	le.PutUint64(b[offFlags:], rootSubvolRDOnly)
	for i := range 16 {
		b[offUUID+i] = byte(i + 1)
		b[offParentUUID+i] = 0xaa
	}
	le.PutUint64(b[offOtransid:], 7)
	le.PutUint64(b[offOtime:], 1700000000)
	le.PutUint32(b[offOtime+8:], 5)
	s := Subvolume{ID: 256}
	if err := decodeRootItem(&s, b); err != nil {
		t.Fatal(err)
	}
	if s.Generation != 42 || !s.ReadOnly || s.UUID != "01020304-0506-0708-090a-0b0c0d0e0f10" ||
		s.ParentUUID != "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa" || s.ReceivedUUID != "" || s.CreatedGen != 7 ||
		!s.Created.Equal(time.Unix(1700000000, 5)) || !s.Snapshot() {
		t.Errorf("%+v", s)
	}
	old := Subvolume{ID: 257}
	if err := decodeRootItem(&old, b[:legacyRootItemSize]); err != nil || old.Generation != 42 || old.UUID != "" {
		t.Errorf("legacy: %+v, %v", old, err)
	}
	if err := decodeRootItem(&old, b[:100]); err == nil {
		t.Error("a short item accepted")
	}
}
