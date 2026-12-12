// SPDX-License-Identifier: GPL-3.0-or-later

package zfsview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/name"
)

// recoverSource is a mounted filesystem with snapshots s01 to sNN.
type recoverSource struct {
	mnt   string
	snaps int
}

func (r recoverSource) Get(context.Context, []string, []string) (map[string]map[string]string, error) {
	return map[string]map[string]string{"tank/home": {"type": "filesystem", "mounted": "yes", "mountpoint": r.mnt, "snapdir": "hidden", "keystatus": "-"}}, nil
}

func (r recoverSource) DatasetSnapshots(context.Context, name.Dataset) ([]zfs.SnapshotRow, error) {
	var out []zfs.SnapshotRow
	for i := 1; i <= r.snaps; i++ {
		out = append(out, zfs.SnapshotRow{Name: fmt.Sprintf("tank/home@s%02d", i), Creation: uint64(1e9 + i)})
	}
	return out, nil
}

// feed gives w's commands back to it until none is left.
func feed(w *recoverWindow, cmd tea.Cmd) {
	for cmd != nil {
		msg := cmd()
		if b, ok := msg.(tea.BatchMsg); ok && len(b) > 0 {
			cmd = b[0]
			continue
		}
		_, cmd = w.Update(msg)
	}
}

// A file with more versions than fit keeps the selected one in view.
func TestRecoverManyVersions(t *testing.T) {
	mnt := filepath.Join(t.TempDir(), "home")
	const n = 30
	for i := 1; i <= n; i++ {
		p := filepath.Join(mnt, ".zfs/snapshot", fmt.Sprintf("s%02d", i), "log.txt")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Repeat("x", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, time.Unix(1e9, 0), time.Unix(1e9+int64(i), 0)); err != nil {
			t.Fatal(err)
		}
	}
	w := &recoverWindow{ds: "tank/home", src: recoverSource{mnt: mnt, snaps: n}, opts: RecoveryOptions{Limit: 50}, loading: true}
	feed(w, w.start)
	feed(w, func() tea.Msg { return tea.KeyPressMsg{Code: tea.KeyEnter} })
	if w.versions == nil || len(w.versions.Versions) != n {
		t.Fatalf("versions: %+v", w.versions)
	}
	for range n - 1 {
		w.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	}
	out := ansi.Strip(w.Render(display(), 100, 16))
	if !strings.Contains(out, "> @s01") || w.vtop == 0 {
		t.Errorf("the last version is not in view:\n%s", out)
	}
}
