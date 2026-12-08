// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"bytes"
	"io/fs"
	"path"
	"strings"
	"testing/fstest"
)

// SysRoot is where the kernel shows Btrfs in sysfs.
const SysRoot = "/sys/fs/btrfs"

// DumpFS is /sys/fs/btrfs from one read of another host: the output of
// grep -rs -e "" /sys/fs/btrfs ("path:line" for every line of every file
// it could read), and the device links of each filesystem (links, by
// UUID), which grep does not follow. A line whose path is not under
// SysRoot is ignored.
func DumpFS(dump []byte, links map[string][]string) fs.FS {
	m := fstest.MapFS{}
	for _, line := range bytes.Split(dump, []byte("\n")) {
		p, text, ok := bytes.Cut(line, []byte(":"))
		if !ok {
			continue
		}
		rel, ok := strings.CutPrefix(string(p), SysRoot+"/")
		if !ok || !fs.ValidPath(rel) {
			continue
		}
		f := m[rel]
		if f == nil {
			f = &fstest.MapFile{}
			m[rel] = f
		}
		f.Data = append(append(f.Data, text...), '\n')
	}
	for uuid, names := range links {
		for _, n := range names {
			if p := path.Join(uuid, "devices", n); fs.ValidPath(p) && n != "" && !strings.Contains(n, "/") {
				m[p] = &fstest.MapFile{Mode: fs.ModeSymlink}
			}
		}
	}
	if len(m) == 0 { // the directory is there, empty: no filesystem mounted
		m["."] = &fstest.MapFile{Mode: fs.ModeDir}
	}
	return m
}
