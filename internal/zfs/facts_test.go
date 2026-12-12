// SPDX-License-Identifier: GPL-3.0-or-later

package zfs

import (
	"context"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/execute"
)

// printing answers every command with out.
type printing string

func (p printing) Read(context.Context, execute.Argv) (execute.Result, error) {
	return execute.Result{Stdout: []byte(p)}, nil
}

func (printing) Stream(context.Context, execute.Argv, func([]byte)) error { return nil }

// A value or hold tag with a line break prints rows of its own: a second
// row for a name and property, or one for something not asked for. They
// are refused, not believed.
func TestGetAndHoldsRefuseForgedRows(t *testing.T) {
	ctx := context.Background()
	names, props := []string{"tank/a", "tank/b"}, []string{"mountpoint", "mounted"}
	rows := "tank/a\tmountpoint\t/a\ntank/a\tmounted\tyes\ntank/b\tmountpoint\t/b\ntank/b\tmounted\tyes\n"
	got, err := NewReader(printing(rows)).Get(ctx, names, props)
	if err != nil || got["tank/b"]["mounted"] != "yes" {
		t.Fatalf("%v, %v", got, err)
	}
	for _, forged := range []string{
		"tank/b\tmounted\tno\n" + rows,
		rows + "tank/c\tmounted\tno\n",
		rows + "tank/a\tkeylocation\tprompt\n",
	} {
		if got, err := NewReader(printing(forged)).Get(ctx, names, props); err == nil {
			t.Errorf("believed %q: %v", forged, got)
		}
	}
	snaps := []string{"tank/a@s"}
	if h, err := NewReader(printing("tank/a@s\tkeep\t1\n")).Holds(ctx, snaps); err != nil || len(h["tank/a@s"]) != 1 {
		t.Errorf("holds: %v, %v", h, err)
	}
	if h, err := NewReader(printing("tank/a@s\tx\t1\ntank/b@s\tfake\t1\n")).Holds(ctx, snaps); err == nil {
		t.Errorf("believed a forged hold: %v", h)
	}
}
