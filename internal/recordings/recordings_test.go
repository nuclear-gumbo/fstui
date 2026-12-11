// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"maps"
	"testing"
	"testing/fstest"
)

// A scenario with a base is the base's files, less those it removed, with
// its own over them.
func TestScenario(t *testing.T) {
	fsys := fstest.MapFS{
		"r/base/a":         {Data: []byte("1")},
		"r/base/sys/b":     {Data: []byte("2")},
		"r/base/sys/c":     {Data: []byte("3")},
		"r/s/base.txt":     {Data: []byte("base\n")},
		"r/s/removed.txt":  {Data: []byte("sys/c\n")},
		"r/s/sys/b":        {Data: []byte("changed")},
		"r/s/d":            {Data: []byte("new")},
		"r/bad/base.txt":   {Data: []byte("../etc\n")},
		"r/whole/only":     {Data: []byte("x")},
		"r/chain/base.txt": {Data: []byte("s\n")},
	}
	got, err := Scenario(fsys, "r/s")
	want := map[string][]byte{"a": []byte("1"), "sys/b": []byte("changed"), "d": []byte("new")}
	if err != nil || !maps.EqualFunc(got, want, func(a, b []byte) bool { return string(a) == string(b) }) {
		t.Errorf("%q, %v", got, err)
	}
	if w, err := Scenario(fsys, "r/whole"); err != nil || len(w) != 1 {
		t.Errorf("%q, %v", w, err)
	}
	if _, err := Scenario(fsys, "r/bad"); err == nil {
		t.Error("a base outside the directory accepted")
	}
	if _, err := Scenario(fsys, "r/chain"); err == nil {
		t.Error("a base based on another accepted")
	}
}
