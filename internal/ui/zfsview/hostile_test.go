// SPDX-License-Identifier: GPL-3.0-or-later

package zfsview

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/name"
)

// hostile is what a remote host's zpool could print where a word is
// expected: a DCS query, an APC image, a hyperlink, a carriage return.
const hostile = "ONLINE\x1bP+q544e\x1b\\\x1b_Gf=100;x\x1b\\\x1b]8;;http://x\x1b\\\rFAULTED"

// sgr is the only escape fstui itself draws: colours and styles.
var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

// Words another host sends back reach the terminal as text, never as
// control sequences, in the overview and the pool's topology.
func TestHostileWordsAreText(t *testing.T) {
	// As another host's zpool status would print it: through the parser.
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "zfs", "2.3.9", "roles", "zpool-status.json"))
	if err != nil {
		t.Fatal(err)
	}
	quoted, _ := json.Marshal(hostile)
	forged := bytes.ReplaceAll(raw, []byte(`"state":"ONLINE"`), append([]byte(`"state":`), quoted...))
	if bytes.Equal(forged, raw) {
		t.Fatal("the hostile state was not put into the recording")
	}
	st, err := zfs.ParsePoolStatus(forged)
	if err != nil {
		t.Fatal(err)
	}
	o := golden(t, "roles")
	o.Status = st[0]
	src := &fakeSource{pools: []zfs.Overview{o}, props: map[name.Pool]zfs.Pool{o.Pool.Name: goldenProps(t, "roles")}}
	p := NewPools(src, defaults())
	p.Update(p.Init()())
	check := func(where, out string) {
		t.Helper()
		if rest := sgr.ReplaceAllString(out, ""); regexp.MustCompile("[\x1b\r\x07]").MatchString(rest) {
			t.Errorf("%s: a control character reached the terminal: %q", where, regexp.MustCompile(".{0,20}[\x1b\r\x07].{0,20}").FindAllString(rest, 5))
		}
	}
	check("overview", p.Render(display(), 120, 30))
	pressKey(p, "enter")
	check("topology", p.Render(display(), 120, 40))
}
