// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// Subvolume is a subvolume or snapshot, read from the kernel's own
// records (ioctls), never from the text of btrfs subvolume list, whose
// names another user can forge (docs/btrfs.md).
type Subvolume struct {
	ID       uint64
	ParentID uint64 // the subvolume it is inside; 5 is the top level
	// Path is relative to the top level ("home/user"), Name its last
	// part; both as the kernel holds them, any bytes but / and NUL.
	Path, Name   termtext.Text
	UUID         string
	ParentUUID   string // set for a snapshot: the subvolume it was taken of
	ReceivedUUID string // set for a received one
	Generation   uint64
	Created      time.Time // otime
	CreatedGen   uint64    // otransid
	ReadOnly     bool
}

// Snapshot reports whether s was made as a snapshot of another.
func (s Subvolume) Snapshot() bool { return s.ParentUUID != "" }

// ErrPartial is returned with the subvolumes a user who is not root
// could reach: those below directories the user cannot open are left out.
var ErrPartial = errors.New("some subvolumes are in directories you cannot open")

// rootItemSize is struct btrfs_root_item (btrfs_tree.h, packed); an item
// written by an old kernel ends at legacyRootItemSize, before the UUIDs.
// fsTreeObjectID is the top-level subvolume (BTRFS_FS_TREE_OBJECTID).
const fsTreeObjectID = 5

const (
	rootItemSize       = 439
	legacyRootItemSize = 239
)

// Offsets in struct btrfs_root_item, little-endian on disk: the inode
// item is 160 bytes, then generation, root_dirid, bytenr, byte_limit,
// bytes_used, last_snapshot, flags (u64), refs (u32), drop_progress (17),
// drop_level, level, generation_v2, the three UUIDs, the four transids
// and four timespecs of 12 bytes. Checked against python-btrfs's
// struct formats and libbtrfsutil's copy_root_item.
const (
	offGeneration   = 160
	offFlags        = 208
	offUUID         = 247
	offParentUUID   = 263
	offReceivedUUID = 279
	offOtransid     = 303
	offOtime        = 339
)

const rootSubvolRDOnly = 1 << 0 // BTRFS_ROOT_SUBVOL_RDONLY

// decodeRootItem fills s from a root item's bytes.
func decodeRootItem(s *Subvolume, b []byte) error {
	if len(b) < legacyRootItemSize {
		return fmt.Errorf("root item of subvolume %d: %d bytes", s.ID, len(b))
	}
	le := binary.LittleEndian
	s.Generation = le.Uint64(b[offGeneration:])
	s.ReadOnly = le.Uint64(b[offFlags:])&rootSubvolRDOnly != 0
	if len(b) < rootItemSize {
		return nil // written before the UUIDs and times existed
	}
	s.UUID = uuidString(b[offUUID : offUUID+16])
	s.ParentUUID = uuidString(b[offParentUUID : offParentUUID+16])
	s.ReceivedUUID = uuidString(b[offReceivedUUID : offReceivedUUID+16])
	s.CreatedGen = le.Uint64(b[offOtransid:])
	s.Created = timespec(le.Uint64(b[offOtime:]), le.Uint32(b[offOtime+8:]))
	return nil
}

func timespec(sec uint64, nsec uint32) time.Time {
	if sec == 0 && nsec == 0 {
		return time.Time{}
	}
	return time.Unix(int64(min(sec, 1<<62)), int64(nsec))
}

// uuidString formats 16 bytes as a UUID; all zero is "" (none).
func uuidString(b []byte) string {
	zero := true
	for _, c := range b {
		if c != 0 {
			zero = false
			break
		}
	}
	if zero {
		return ""
	}
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}
