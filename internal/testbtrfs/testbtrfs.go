// SPDX-License-Identifier: GPL-3.0-or-later

// Package testbtrfs builds throwaway Btrfs filesystems on sparse files for
// integration tests, and refuses to change anything it did not make.
//
// Every filesystem it creates is labelled Prefix plus a random suffix, lives
// on files under Dir attached as loop devices, is mounted under Dir/mnt, and
// is unmounted, detached and deleted when the test ends, whether it passed or
// not. A device is used only if it is a loop device whose backing file is
// one of this package's (Guard). Leftovers from a killed run are removed by
// scripts/test-clean.sh, which matches the same prefix and directory.
//
// Like testpool it starts processes itself, with the same fixed
// environment, and only test files may import it (depguard), so it is never
// linked into fstui.
package testbtrfs

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Prefix starts the label and file names of every filesystem this package
// creates, as testpool's pools do.
const Prefix = "fstuitest_"

// Dir holds the backing files and mount points, shared with testpool.
const Dir = "/var/tmp/fstui-test"

// imageSize is the sparse size of each backing file: Btrfs needs about
// 114 MiB a device, and the scrub and balance tests write a few hundred.
const imageSize = 1 << 30

// env matches execute's fixed environment.
var env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}

// FS is a mounted test filesystem.
type FS struct {
	Label   string
	Images  []string // backing files, in mkfs order
	Devices []string // their loop devices, in the same order
	// disk is the real disk of OnDisk, wiped again when the test ends.
	disk  string
	Mount string
	t     testing.TB
}

// New makes a Btrfs filesystem of n sparse files with the data and
// metadata profile given ("single", "dup", "raid1", ...), and mounts it.
// Everything is undone when the test finishes.
func New(t testing.TB, profile string, n int) *FS {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root: loop devices and mounts")
	}
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	fs := &FS{Label: Prefix + "b" + hex.EncodeToString(suffix), t: t}
	if err := prepareDir(Dir); err != nil {
		t.Fatal(err)
	}
	if err := prepareDir(filepath.Join(Dir, "mnt")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fs.destroy)
	for i := range n {
		img := filepath.Join(Dir, fmt.Sprintf("%s-%d.img", fs.Label, i))
		if err := createSparse(img); err != nil {
			t.Fatal(err)
		}
		fs.Images = append(fs.Images, img)
		dev := strings.TrimSpace(string(fs.must("losetup", "--find", "--show", img)))
		if err := Guard(dev); err != nil {
			t.Fatal(err)
		}
		fs.Devices = append(fs.Devices, dev)
	}
	args := []string{"-q", "-f", "-L", fs.Label, "-d", profile, "-m", profile}
	fs.must("mkfs.btrfs", append(args, fs.Devices...)...)
	fs.Mount = filepath.Join(Dir, "mnt", fs.Label)
	if err := os.Mkdir(fs.Mount, 0o750); err != nil {
		t.Fatal(err)
	}
	fs.must("mount", "-t", "btrfs", fs.Devices[0], fs.Mount)
	return fs
}

// OnDisk makes a single-device filesystem on the first real disk a
// person listed in testdata/allowed-devices.conf (CONTRIBUTING.md),
// which scripts/integration.sh names in FSTUI_ALLOWED_DEVICES. The disk
// must be empty, with no partitions and no signature blkid knows; when
// the test ends the filesystem is unmounted and its signature wiped,
// leaving it empty again. Without such a disk the test is skipped.
func OnDisk(t testing.TB) *FS {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root: mkfs and mounts")
	}
	allowed := allowedDevices(t)
	if len(allowed) == 0 {
		t.Skip("no device in testdata/allowed-devices.conf")
	}
	dev, err := filepath.EvalSymlinks(allowed[0])
	if err != nil {
		t.Fatal(err)
	}
	if why := notEmpty(dev); why != "" {
		t.Skipf("%s (%s) is not empty: %s", allowed[0], dev, why)
	}
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	fs := &FS{Label: Prefix + "d" + hex.EncodeToString(suffix), t: t, Devices: []string{dev}}
	if err := prepareDir(Dir); err != nil {
		t.Fatal(err)
	}
	if err := prepareDir(filepath.Join(Dir, "mnt")); err != nil {
		t.Fatal(err)
	}
	fs.must("mkfs.btrfs", "-q", "-L", fs.Label, dev)
	fs.disk = dev
	t.Cleanup(fs.destroy)
	fs.Mount = filepath.Join(Dir, "mnt", fs.Label)
	if err := os.Mkdir(fs.Mount, 0o750); err != nil {
		t.Fatal(err)
	}
	fs.must("mount", "-t", "btrfs", dev, fs.Mount)
	return fs
}

// notEmpty says why a disk is not empty: partitions, or a signature.
func notEmpty(dev string) string {
	name := filepath.Base(dev)
	entries, err := os.ReadDir(filepath.Join("/sys/block", name))
	if err != nil {
		return err.Error()
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), name) {
			return "it has partition " + e.Name()
		}
	}
	if out, err := run("blkid", "-p", dev); err == nil {
		return "blkid finds " + strings.TrimSpace(string(out))
	}
	return ""
}

// allowedDevices are the /dev/disk/by-id paths in the file
// FSTUI_ALLOWED_DEVICES names; none without it.
func allowedDevices(t testing.TB) []string {
	t.Helper()
	path := os.Getenv("FSTUI_ALLOWED_DEVICES")
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path) //nolint:gosec // the list a person wrote, named by the test runner
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case !strings.HasPrefix(line, "/dev/disk/by-id/") || strings.Contains(line, ".."):
			t.Fatalf("testbtrfs: %s lists %q, which is not a /dev/disk/by-id path", path, line)
		default:
			out = append(out, line)
		}
	}
	return out
}

// Guard refuses a device unless it is a loop device whose backing file is
// one of this package's: under Dir and named with Prefix.
func Guard(dev string) error {
	name := filepath.Base(dev)
	if !strings.HasPrefix(dev, "/dev/loop") || strings.Contains(name, "/") {
		return fmt.Errorf("testbtrfs: refusing %q: not a loop device", dev)
	}
	b, err := os.ReadFile(filepath.Join("/sys/block", name, "loop", "backing_file")) //nolint:gosec // sysfs, under a name checked to be a loop device
	if err != nil {
		return fmt.Errorf("testbtrfs: refusing %q: %w", dev, err)
	}
	file := strings.TrimSpace(string(b))
	if filepath.Dir(file) != Dir || !strings.HasPrefix(filepath.Base(file), Prefix) {
		return fmt.Errorf("testbtrfs: refusing %q: backed by %q, not a test image", dev, file)
	}
	return nil
}

// Path is a path inside the filesystem.
func (fs *FS) Path(rel string) string { return filepath.Join(fs.Mount, rel) }

// Subvolume creates a subvolume at rel and returns its path.
func (fs *FS) Subvolume(rel string) string {
	fs.must("btrfs", "subvolume", "create", fs.Path(rel))
	return fs.Path(rel)
}

// Snapshot snapshots src (relative) at dst, read-only if ro.
func (fs *FS) Snapshot(src, dst string, ro bool) string {
	args := []string{"subvolume", "snapshot"}
	if ro {
		args = append(args, "-r")
	}
	fs.must("btrfs", append(args, fs.Path(src), fs.Path(dst))...)
	return fs.Path(dst)
}

// Write writes n random bytes to rel and syncs.
func (fs *FS) Write(rel string, n int) {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	if err := os.WriteFile(fs.Path(rel), b, 0o644); err != nil { //nolint:gosec // a test file anyone may read
		fs.t.Fatal(err)
	}
	fs.Sync()
}

// Sync commits the filesystem.
func (fs *FS) Sync() { fs.must("btrfs", "filesystem", "sync", fs.Mount) }

// OpenToAll bind-mounts the filesystem where every user can reach it,
// for tests of what a user who is not root sees (Dir is root's only),
// and returns that path. It is unmounted when the test ends.
func (fs *FS) OpenToAll() string {
	fs.t.Helper()
	dir, err := os.MkdirTemp("/run", Prefix)
	if err != nil {
		fs.t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil { //nolint:gosec // to be reachable by every user, for this test
		fs.t.Fatal(err)
	}
	fs.must("mount", "--bind", fs.Mount, dir)
	fs.t.Cleanup(func() {
		_, _ = run("umount", dir)
		_ = os.Remove(dir)
	})
	return dir
}

// MountSubvolume mounts the subvolume rel alone where every user can
// reach it, as OpenToAll does, and returns that path.
func (fs *FS) MountSubvolume(rel string) string {
	fs.t.Helper()
	dir, err := os.MkdirTemp("/run", Prefix)
	if err != nil {
		fs.t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil { //nolint:gosec // to be reachable by every user, for this test
		fs.t.Fatal(err)
	}
	fs.must("mount", "-t", "btrfs", "-o", "subvol="+rel, fs.Devices[0], dir)
	fs.t.Cleanup(func() {
		_, _ = run("umount", dir)
		_ = os.Remove(dir)
	})
	return dir
}

// AsNobody runs this test binary again as the user nobody, with only the
// environment given, running the tests matched by run; it returns what
// that run printed. Tests of what a user who is not root sees use it.
func AsNobody(t testing.TB, run string, env ...string) ([]byte, error) {
	t.Helper()
	setpriv, err := lookPath("setpriv")
	if err != nil {
		t.Skip("needs setpriv")
	}
	cmd := exec.Command(setpriv, "--reuid=65534", "--regid=65534", "--clear-groups", os.Args[0], "-test.run", run) //nolint:gosec,noctx // this test binary
	cmd.Env = env
	return cmd.CombinedOutput() //nolint:wrapcheck // the test reports it
}

// CorruptData overwrites most of device i's image with random bytes,
// leaving its first 100 MiB (the superblock at 64 KiB and its copy at 64
// MiB) alone, so that the filesystem still mounts and the other copies of
// a RAID1 can repair what scrub finds. It writes through the backing
// file, as damage on the disk would appear.
func (fs *FS) CorruptData(i int) {
	fs.t.Helper()
	if err := Guard(fs.Devices[i]); err != nil {
		fs.t.Fatal(err)
	}
	f, err := os.OpenFile(fs.Images[i], os.O_WRONLY, 0)
	if err != nil {
		fs.t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // synced below
	junk := make([]byte, 1<<20)
	for off := int64(100 << 20); off < imageSize; off += int64(len(junk)) {
		_, _ = rand.Read(junk)
		if _, err := f.WriteAt(junk, off); err != nil {
			fs.t.Fatal(err)
		}
	}
	if err := f.Sync(); err != nil {
		fs.t.Fatal(err)
	}
}

// Scrub scrubs in the foreground and returns how it ended: scrub -B exits
// non-zero when it found errors, which a test may want.
func (fs *FS) Scrub() error {
	_, err := run("btrfs", "scrub", "start", "-B", fs.Mount)
	return err
}

// UUID is the filesystem's UUID, as /sys/fs/btrfs names it.
func (fs *FS) UUID() string {
	return strings.TrimSpace(string(fs.must("blkid", "-o", "value", "-s", "UUID", fs.Devices[0])))
}

// must runs a command and fails the test if it does not succeed. Every
// device argument has passed Guard when the filesystem was made.
func (fs *FS) must(tool string, args ...string) []byte {
	fs.t.Helper()
	out, err := run(tool, args...)
	if err != nil {
		fs.t.Fatalf("%s %s: %v", tool, strings.Join(args, " "), err)
	}
	return out
}

func run(tool string, args ...string) ([]byte, error) {
	path, err := lookPath(tool)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(path, args...) //nolint:gosec,noctx // a fixed system tool; mkfs and mount must not time out
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// lookPath finds a tool in the system directories only, as execute does.
func lookPath(tool string) (string, error) {
	for _, d := range []string{"/usr/sbin", "/usr/bin", "/sbin", "/bin"} {
		p := filepath.Join(d, tool)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("testbtrfs: %s not found in a system directory", tool)
}

// destroy unmounts, detaches and deletes, retrying the unmount while the
// filesystem is busy (a scrub or balance just stopped).
func (fs *FS) destroy() {
	if fs.Mount != "" {
		var err error
		for range 20 {
			if _, err = run("umount", fs.Mount); err == nil || !mounted(fs.Mount) {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		if mounted(fs.Mount) {
			fs.t.Errorf("testbtrfs: %s still mounted: %v", fs.Mount, err)
			return
		}
		_ = os.Remove(fs.Mount)
	}
	if fs.disk != "" {
		if out, err := run("wipefs", "-q", "-a", fs.disk); err != nil {
			fs.t.Errorf("testbtrfs: wiping %s: %v: %s", fs.disk, err, out)
		}
		return
	}
	for _, dev := range fs.Devices {
		if Guard(dev) == nil {
			_, _ = run("losetup", "-d", dev)
		}
	}
	for _, img := range fs.Images {
		_ = os.Remove(img)
	}
}

func mounted(path string) bool {
	b, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[1] == path {
			return true
		}
	}
	return false
}

// prepareDir makes dir if missing and refuses it unless root owns it and
// no one else may write to it: /var/tmp is writable by everyone.
func prepareDir(dir string) error {
	if err := os.Mkdir(dir, 0o750); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("testbtrfs: %w", err)
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("testbtrfs: %w", err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case !fi.IsDir():
		return fmt.Errorf("testbtrfs: %s is not a directory (a symlink?); remove it", dir)
	case !ok || st.Uid != 0:
		return fmt.Errorf("testbtrfs: %s is not owned by root; remove it", dir)
	case fi.Mode().Perm()&0o022 != 0:
		return fmt.Errorf("testbtrfs: %s is writable by group or others (mode %v); remove it", dir, fi.Mode().Perm())
	}
	return nil
}

func createSparse(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // a new file under Dir, which prepareDir checked
	if err != nil {
		return err //nolint:wrapcheck // names the file
	}
	defer f.Close()              //nolint:errcheck // truncated below; a close error loses nothing written
	return f.Truncate(imageSize) //nolint:wrapcheck // as above
}
