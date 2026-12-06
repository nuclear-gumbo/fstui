// SPDX-License-Identifier: GPL-3.0-or-later

package zfs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// receiveRecording reads testdata/zfs/2.3.9/receive (scripts/capture-receive.sh).
func receiveRecording(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "zfs", "2.3.9", "receive", name)) // test data
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseTarget(t *testing.T) {
	full, err := ParseTarget(receiveRecording(t, "full-target.txt"))
	if err != nil || !full.Exists || full.Name != "fstuitest_recv/dst/a" || full.Type != "filesystem" ||
		full.ResumeToken != "" || full.Written != 0 || full.CanMount != "on" || full.Mountpoint.Raw() != "none" {
		t.Errorf("full: %+v, %v", full, err)
	}
	changed, err := ParseTarget(receiveRecording(t, "changed-target.txt"))
	if err != nil || changed.Written != 4212736 {
		t.Errorf("changed: %+v, %v", changed, err)
	}
	for _, name := range []string{"cut-full-target.txt", "cut-incr-target.txt"} {
		cut, err := ParseTarget(receiveRecording(t, name))
		if err != nil || !strings.HasPrefix(cut.ResumeToken, "1-") {
			t.Errorf("%s: %+v, %v", name, cut, err)
		}
	}
}

// A token that is not what zfs prints never reaches a command line.
func TestParseTargetRefusesAForgedToken(t *testing.T) {
	line := "pool/a\tfilesystem\t1\t2\t-t /etc/shadow\t0\tnone\ton\n"
	if _, err := ParseTarget([]byte(line)); err == nil {
		t.Error("accepted")
	}
	if validToken("--help") || validToken("") || !validToken("1-b786c7206-c0-789c63") {
		t.Error("validToken")
	}
}

func TestParseGUIDPoints(t *testing.T) {
	src, err := ParseGUIDPoints(receiveRecording(t, "source-points.txt"))
	if err != nil || len(src) != 4 {
		t.Fatalf("%+v, %v", src, err)
	}
	if src[1].Name != "fstuitest_recv/src#b1" || !src[1].Bookmark || src[1].GUID != src[0].GUID || src[0].Short() != "s1" {
		t.Errorf("bookmark %+v", src[1])
	}
	dst, err := ParseGUIDPoints(receiveRecording(t, "incr-points.txt"))
	if err != nil || len(dst) != 2 || dst[0].GUID != src[0].GUID || dst[1].GUID != src[2].GUID {
		t.Errorf("received copies keep their GUIDs: %+v, %v", dst, err)
	}
	if _, err := ParseGUIDPoints([]byte("pool/a\tfilesystem\t1\t2\n")); err == nil {
		t.Error("a filesystem accepted as a point")
	}
}

// What a token resumes is the source's own snapshot, by GUID: s3, and
// for the incremental token from s1.
func TestParseResume(t *testing.T) {
	src, err := ParseGUIDPoints(receiveRecording(t, "source-points.txt"))
	if err != nil {
		t.Fatal(err)
	}
	s1, s3 := src[0].GUID, src[3].GUID
	full, err := ParseResume(receiveRecording(t, "cut-full-resumes.txt"))
	if err != nil || full.ToName != "fstuitest_recv/src@s3" || full.FromGUID != 0 || full.ToGUID != s3 || full.Size == 0 {
		t.Errorf("full: %+v, %v", full, err)
	}
	incr, err := ParseResume(receiveRecording(t, "cut-incr-resumes.txt"))
	if err != nil || incr.FromGUID != s1 || incr.ToGUID != s3 || incr.Size == 0 || incr.Size >= full.Size {
		t.Errorf("incremental: %+v, %v", incr, err)
	}
	if _, err := ParseResume([]byte("size\t1\n")); err == nil {
		t.Error("no snapshot accepted")
	}
}
