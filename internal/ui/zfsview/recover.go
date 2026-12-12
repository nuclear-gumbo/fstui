// SPDX-License-Identifier: GPL-3.0-or-later

package zfsview

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/format"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/keys"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/name"
	"github.com/nuclear-gumbo/fstui/internal/zfs/snapfiles"
)

// RecoverSource reads what the recovery window needs; *zfs.Reader is one.
type RecoverSource interface {
	Get(ctx context.Context, names, props []string) (map[string]map[string]string, error)
	DatasetSnapshots(ctx context.Context, ds name.Dataset) ([]zfs.SnapshotRow, error)
}

// RecoveryOptions set up file recovery.
type RecoveryOptions struct {
	Source RecoverSource
	// Files reads the files: nil on this machine, else over ssh.
	Files snapfiles.FS
	// Limit bounds the snapshots read per folder (recovery.snapshots);
	// Hide are the noise patterns (recovery.hide).
	Limit int
	Hide  []string
	// CanRestore is set when the write module is built in.
	CanRestore bool
	// FileRoot, if set, is where the files are instead of /: the demo's.
	FileRoot string
}

// recoverWindow browses a mounted filesystem as now and as its
// snapshots hold it, and restores from them through the change menu.
type recoverWindow struct {
	ds   string
	src  RecoverSource
	opts RecoveryOptions
	tree snapfiles.Tree

	rel      string
	dir      snapfiles.Dir
	rows     []snapfiles.Entry
	cursor   int
	top      int
	loading  bool
	problem  string // why nothing can be browsed
	err      string // the last folder read failed
	note     string
	all      bool // noise shown
	deleted  bool // deleted entries only
	versions *snapfiles.Entry
	vcursor  int
	vtop     int    // the first version shown
	firstRow int    // the line the first row is drawn on
	blur     bool   // drawn without the focus
	stamp    string // how times are written, shorter in a narrow window
}

type recoverOpenMsg struct {
	w       *recoverWindow
	tree    snapfiles.Tree
	problem string
}

type recoverDirMsg struct {
	w   *recoverWindow
	rel string
	dir snapfiles.Dir
	err error
	// keep is the name to put the cursor on.
	keep string
}

// recoverFiles opens ds in the Recovery view.
func recoverFiles(ds string) tea.Cmd {
	return func() tea.Msg { return ui.RecoverFilesMsg{Dataset: ds} }
}

// start checks the filesystem can be browsed and finds its snapshots.
func (w *recoverWindow) start() tea.Msg {
	ds := termtext.New(w.ds).Display()
	ctx := context.Background()
	n, err := name.ParseDataset(w.ds)
	if err != nil {
		return recoverOpenMsg{w: w, problem: err.Error()}
	}
	props, err := w.src.Get(ctx, []string{w.ds}, []string{"type", "mounted", "mountpoint", "snapdir", "keystatus"})
	if err != nil {
		return recoverOpenMsg{w: w, problem: "Could not read " + ds + ": " + err.Error()}
	}
	p := props[w.ds]
	switch {
	case p["type"] != "filesystem":
		return recoverOpenMsg{w: w, problem: ds + " is not a filesystem."}
	case p["keystatus"] == "unavailable":
		return recoverOpenMsg{w: w, problem: "The key of " + ds + " is not loaded."}
	case p["mounted"] != "yes" || !filepath.IsAbs(p["mountpoint"]):
		return recoverOpenMsg{w: w, problem: ds + " is not mounted."}
	case p["snapdir"] == "disabled":
		return recoverOpenMsg{w: w, problem: "snapdir is disabled on " + ds + "; set it to hidden to recover files."}
	}
	rows, err := w.src.DatasetSnapshots(ctx, n)
	if err != nil {
		return recoverOpenMsg{w: w, problem: "Could not list the snapshots of " + ds + ": " + err.Error()}
	}
	if len(rows) == 0 {
		return recoverOpenMsg{w: w, problem: ds + " has no snapshots."}
	}
	tree := snapfiles.Tree{Mountpoint: filepath.Join(cmp.Or(w.opts.FileRoot, "/"), p["mountpoint"]), Limit: w.opts.Limit, Hide: w.opts.Hide, FS: w.opts.Files}
	for _, r := range slices.Backward(rows) { // newest first
		_, short, _ := strings.Cut(r.Name, "@")
		tree.Snapshots = append(tree.Snapshots, snapfiles.Snapshot{Name: short, Created: format.Unix(r.Creation)})
	}
	return recoverOpenMsg{w: w, tree: tree}
}

// read reads folder rel, putting the cursor on keep when it is listed.
func (w *recoverWindow) read(rel, keep string) tea.Cmd {
	tree := w.tree
	return func() tea.Msg {
		d, err := tree.Read(context.Background(), rel)
		return recoverDirMsg{w: w, rel: rel, dir: d, err: err, keep: keep}
	}
}

func (w *recoverWindow) Busy() bool { return false }

// Dismissible implements ui.Dismissible: the window only reads.
func (w *recoverWindow) Dismissible() bool { return true }

func (w *recoverWindow) Keys() []key.Binding {
	if w.versions != nil {
		return []key.Binding{keys.As(keys.Select, "restore this version"), keys.As(keys.Down, "next"), keys.As(keys.Up, "previous"), keys.As(keys.Back, "back to the folder")}
	}
	out := []key.Binding{keys.As(keys.Select, "open"), keyUp}
	return append(out, keyShowHidden, keyDeletedOnly, keys.As(keys.Down, "next"), keys.As(keys.Up, "previous"), keys.As(keys.Back, "up, or close"))
}

var (
	keyUp          = key.NewBinding(key.WithKeys("backspace", "left"), key.WithHelp("backspace", "up a folder"))
	keyShowHidden  = key.NewBinding(key.WithKeys("."), key.WithHelp(".", "show or hide temporary files"))
	keyDeletedOnly = key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "deleted only, or all"))
)

func (w *recoverWindow) Update(msg tea.Msg) (ui.Modal, tea.Cmd) {
	switch msg := msg.(type) {
	case recoverOpenMsg:
		if msg.w == w {
			if msg.problem != "" {
				w.loading, w.problem = false, msg.problem
				return w, nil
			}
			w.tree = msg.tree
			return w, w.read("", "")
		}
	case recoverDirMsg:
		if msg.w == w {
			w.loaded(msg)
		}
	case ui.ScrollMsg:
		w.move(msg.Delta)
	case ui.ClickMsg:
		return w.click(msg)
	case tea.KeyPressMsg:
		return w.key(msg)
	}
	return w, nil
}

// loaded shows a folder read.
func (w *recoverWindow) loaded(msg recoverDirMsg) {
	w.loading = false
	if msg.err != nil {
		w.err = msg.err.Error()
		return
	}
	w.err, w.rel, w.dir, w.versions = "", msg.rel, msg.dir, nil
	w.filter()
	w.cursor, w.top = 0, 0
	for i, e := range w.rows {
		if e.Name == msg.keep {
			w.cursor = i
		}
	}
}

// filter is the folder's entries as shown: folders first, then by name,
// the noise and what was not deleted left out on request.
func (w *recoverWindow) filter() {
	w.rows = w.rows[:0]
	for _, e := range w.dir.Entries {
		if e.Hidden && !w.all || w.deleted && e.State() != snapfiles.Deleted {
			continue
		}
		w.rows = append(w.rows, e)
	}
	slices.SortStableFunc(w.rows, func(a, b snapfiles.Entry) int {
		if isDir(a) != isDir(b) {
			if isDir(a) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	w.cursor = min(w.cursor, max(len(w.rows)-1, 0))
}

func isDir(e snapfiles.Entry) bool {
	if e.Now != nil {
		return e.Now.Dir
	}
	return len(e.Versions) > 0 && e.Versions[0].Dir
}

func (w *recoverWindow) move(delta int) {
	if w.versions != nil {
		w.vcursor = max(min(w.vcursor+delta, len(w.versions.Versions)-1), 0)
		return
	}
	w.cursor = max(min(w.cursor+delta, len(w.rows)-1), 0)
}

func (w *recoverWindow) key(msg tea.KeyPressMsg) (ui.Modal, tea.Cmd) {
	w.note = ""
	switch {
	case key.Matches(msg, keys.Get(keys.Down)):
		w.move(1)
	case key.Matches(msg, keys.Get(keys.Up)):
		w.move(-1)
	case key.Matches(msg, keys.Get(keys.First)):
		w.move(-len(w.rows))
	case key.Matches(msg, keys.Get(keys.Last)):
		w.move(len(w.rows))
	case w.versions != nil && key.Matches(msg, keys.Get(keys.Back), keyUp):
		w.versions = nil
	case key.Matches(msg, keys.Get(keys.Back)) && w.rel == "" || w.problem != "" && key.Matches(msg, keys.Get(keys.Select)):
		return nil, nil
	case key.Matches(msg, keys.Get(keys.Back), keyUp):
		return w, w.up()
	case w.versions != nil && key.Matches(msg, keys.Get(keys.Select), keys.Get(keys.Actions)):
		return w, w.restore(*w.versions, w.versions.Versions[w.vcursor].Snapshot)
	case key.Matches(msg, keys.Get(keys.Select)):
		return w, w.open()
	case key.Matches(msg, keys.Get(keys.Actions)):
		if e, ok := w.selected(); ok && len(e.Versions) > 0 {
			return w, w.restore(e, e.Versions[0].Snapshot)
		}
		w.note = "No other version in the snapshots."
	case key.Matches(msg, keyShowHidden):
		w.all = !w.all
		w.filter()
	case key.Matches(msg, keyDeletedOnly):
		w.deleted = !w.deleted
		w.filter()
	}
	return w, nil
}

// click selects the row clicked; a click on the selected row opens it,
// as enter does.
func (w *recoverWindow) click(msg ui.ClickMsg) (ui.Modal, tea.Cmd) {
	i := msg.Y - w.firstRow
	if w.versions != nil {
		i += w.vtop
		if i < w.vtop || i >= len(w.versions.Versions) {
			return w, nil
		}
		if i == w.vcursor {
			return w.key(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
		w.vcursor = i
		return w, nil
	}
	i += w.top
	if i < w.top || i >= len(w.rows) {
		return w, nil
	}
	if i == w.cursor {
		return w.key(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	w.cursor = i
	return w, nil
}

func (w *recoverWindow) selected() (snapfiles.Entry, bool) {
	if w.cursor >= len(w.rows) {
		return snapfiles.Entry{}, false
	}
	return w.rows[w.cursor], true
}

// open goes into a folder, or lists a file's versions.
func (w *recoverWindow) open() tea.Cmd {
	e, ok := w.selected()
	switch {
	case !ok:
		return nil
	case isDir(e):
		w.loading = true
		return w.read(path.Join(w.rel, e.Name), "")
	case len(e.Versions) == 0:
		w.note = "No other version in the snapshots."
		return nil
	}
	w.versions, w.vcursor, w.vtop = &e, 0, 0
	return nil
}

// up goes to the folder above, the cursor on the one left.
func (w *recoverWindow) up() tea.Cmd {
	parent, name := path.Split(w.rel)
	w.loading = true
	return w.read(strings.TrimSuffix(parent, "/"), name)
}

// restore opens the change menu for e as snapshot snap holds it, which
// comes back to this window, read again, when it closes.
func (w *recoverWindow) restore(e snapfiles.Entry, snap string) tea.Cmd {
	if !w.opts.CanRestore {
		w.note = "This build cannot restore files."
		return nil
	}
	t := w.target(e, snap)
	return func() tea.Msg { return ui.OpenMenuMsg{Target: t} }
}

// target is e as snapshot snap holds it, for the change menu.
func (w *recoverWindow) target(e snapfiles.Entry, snap string) ui.Target {
	return ui.Target{Backend: "zfs", Kind: "file", Names: []string{w.ds + "@" + snap}, Path: path.Join(w.rel, e.Name), Label: e.Name}
}

// selection is what a restores: the version selected in a file's
// versions, else the newest other version of the entry selected.
func (w *recoverWindow) selection() (ui.Target, bool) {
	if w.versions != nil {
		return w.target(*w.versions, w.versions.Versions[w.vcursor].Snapshot), true
	}
	e, ok := w.selected()
	if !ok || len(e.Versions) == 0 {
		return ui.Target{}, false
	}
	return w.target(e, e.Versions[0].Snapshot), true
}

// selectedName is the name the cursor is on, to keep it there.
func (w *recoverWindow) selectedName() string {
	if e, ok := w.selected(); ok {
		return e.Name
	}
	return ""
}

var stateWords = map[snapfiles.State]struct {
	word string
	tok  theme.Token
}{
	snapfiles.Deleted: {"deleted", theme.Error}, snapfiles.Changed: {"changed", theme.Warn}, snapfiles.New: {"new", theme.Muted},
}

func (w *recoverWindow) Render(d ui.Display, width, height int) string {
	iw, ih := ui.Inner(width, height)
	muted := d.Palette.Style(theme.Muted)
	where := filepath.Join(strings.TrimPrefix(w.tree.Mountpoint, w.opts.FileRoot), w.rel)
	lines := []string{ansi.Truncate(termtext.New("/"+strings.TrimPrefix(where, "/")).Display(), iw, "…")}
	switch {
	case w.problem != "":
		lines = []string{d.Palette.Style(theme.Warn).Render(ansi.Wrap(w.problem, iw, ""))}
	case w.loading && w.dir.Entries == nil:
		lines = append(lines, muted.Render("Reading the folder and its snapshots…"))
	case w.versions != nil:
		lines = append(lines, w.versionLines(d, iw, ih)...)
	default:
		lines = append(lines, w.summary(iw))
		lines = append(lines, w.rowLines(d, iw, ih)...)
	}
	for _, s := range []string{w.err, w.note} {
		if s != "" {
			lines = append(lines, d.Palette.Style(theme.Warn).Render(ansi.Truncate(termtext.New(s).Display(), iw, "…")))
		}
	}
	if w.problem != "" {
		lines = append(lines, "", muted.Render("esc closes"))
	}
	return ui.Panel{Title: ansi.Truncate(termtext.New(w.ds).Display(), iw-2, "…"), Focused: !w.blur}.Render(d, strings.Join(lines, "\n"), width, height)
}

// summary counts what the folder holds and says what is left out.
func (w *recoverWindow) summary(iw int) string {
	counts := map[snapfiles.State]int{}
	for _, e := range w.dir.Entries {
		if !e.Hidden || w.all {
			counts[e.State()]++
		}
	}
	parts := []string{fmt.Sprintf("%d deleted, %d changed", counts[snapfiles.Deleted], counts[snapfiles.Changed])}
	if w.loading {
		parts = []string{"reading…"}
	}
	if w.dir.Hidden > 0 && !w.all {
		parts = append(parts, fmt.Sprintf("%d temporary %s hidden", w.dir.Hidden, format.Plural(w.dir.Hidden, "file", "files")))
	}
	if w.deleted {
		parts = append(parts, "deleted only")
	}
	parts = append(parts, fmt.Sprintf("%d of %d snapshots read", w.dir.Read, len(w.tree.Snapshots)))
	if w.dir.Unreadable > 0 {
		parts = append(parts, fmt.Sprintf("%d you may not open", w.dir.Unreadable))
	}
	if w.dir.Truncated {
		parts = append(parts, fmt.Sprintf("only the first %d names", snapfiles.DefaultMaxEntries))
	}
	return ansi.Truncate(strings.Join(parts, " · "), iw, "…")
}

// rowLines are the header and the visible rows.
func (w *recoverWindow) rowLines(d ui.Display, iw, ih int) []string {
	muted, accent := d.Palette.Style(theme.Muted), d.Palette.Style(theme.Accent).Bold(true)
	if len(w.rows) == 0 {
		w.firstRow = -1
		if w.deleted {
			return []string{muted.Render("Nothing was deleted here.")}
		}
		return []string{muted.Render("Empty folder.")}
	}
	shown := max(ih-6, 3)
	if w.cursor < w.top {
		w.top = w.cursor
	}
	if w.cursor >= w.top+shown {
		w.top = w.cursor - shown + 1
	}
	w.stamp = "2006-01-02 15:04"
	if iw < 100 { // the year gives way to the name and the snapshot
		w.stamp = "01-02 15:04"
	}
	snapCol := len("SNAPSHOT")
	for _, e := range w.rows {
		if len(e.Versions) > 0 {
			snapCol = max(snapCol, len(termtext.New(e.Versions[0].Snapshot).Display())+1)
		}
	}
	// the name takes what the state, size, time and snapshot leave
	nameCol := max(min(iw-2-8-1-1-9-2-len(w.stamp)-2-min(snapCol, 24), 60), 12)
	out := []string{muted.Render(fmt.Sprintf("  %-8s %-*s %9s  %-*s  %s", "STATE", nameCol, "NAME", "SIZE", len(w.stamp), "MODIFIED", "SNAPSHOT"))}
	w.firstRow = 3 // the path, the summary and the header
	for i := w.top; i < len(w.rows) && i < w.top+shown; i++ {
		mark := "  "
		if i == w.cursor {
			mark = accent.Render(">") + " "
		}
		out = append(out, ansi.Truncate(mark+w.row(d, w.rows[i], nameCol), iw, "…"))
	}
	if more := len(w.rows) - (w.top + shown); more > 0 {
		out = append(out, muted.Render(fmt.Sprintf("  … %d more", more)))
	}
	return out
}

// row is one entry: its state, name, size and time (now, or in the
// newest snapshot holding it), and that snapshot.
func (w *recoverWindow) row(d ui.Display, e snapfiles.Entry, nameCol int) string {
	sw := stateWords[e.State()]
	state := fmt.Sprintf("%-8s", sw.word)
	if sw.word != "" {
		state = d.Palette.Style(sw.tok).Render(state)
	}
	info, where := e.Now, ""
	if len(e.Versions) > 0 {
		where = "@" + e.Versions[0].Snapshot
		if info == nil {
			info = &e.Versions[0].Info
		}
	}
	n := termtext.New(e.Name).Display()
	if isDir(e) {
		n += "/"
	}
	size, mod := "", ""
	if info != nil {
		mod = info.ModTime.Format(w.stamp)
		if !info.Dir {
			size = format.Size(uint64(max(info.Size, 0)), d.Exact)
		}
	}
	return fmt.Sprintf("%s %-*s %9s  %-*s  %s", state, nameCol, ansi.Truncate(n, nameCol, "…"), size, len(w.stamp), mod, termtext.New(where).Display())
}

// versionLines list a file's versions in the snapshots, newest first.
func (w *recoverWindow) versionLines(d ui.Display, iw, ih int) []string {
	muted, accent := d.Palette.Style(theme.Muted), d.Palette.Style(theme.Accent).Bold(true)
	e := w.versions
	now := "not here now"
	if e.Now != nil {
		now = "now " + format.Size(uint64(max(e.Now.Size, 0)), d.Exact) + ", modified " + e.Now.ModTime.Format("2006-01-02 15:04")
	}
	out := []string{
		ansi.Truncate(termtext.New(e.Name).Display()+": "+now, iw, "…"),
		muted.Render(fmt.Sprintf("  %-28s %-16s %10s  %s", "SNAPSHOT", "MODIFIED", "SIZE", "HELD BY")),
	}
	w.firstRow = 3
	shown := max(ih-6, 3)
	if w.vcursor < w.vtop {
		w.vtop = w.vcursor
	}
	if w.vcursor >= w.vtop+shown {
		w.vtop = w.vcursor - shown + 1
	}
	for i := w.vtop; i < len(e.Versions) && i < w.vtop+shown; i++ {
		v := e.Versions[i]
		mark := "  "
		if i == w.vcursor {
			mark = accent.Render(">") + " "
		}
		row := fmt.Sprintf("%-28s %-16s %10s  %d %s", ansi.Truncate("@"+termtext.New(v.Snapshot).Display(), 28, "…"), v.ModTime.Format("2006-01-02 15:04"),
			format.Size(uint64(max(v.Size, 0)), d.Exact), v.Held, format.Plural(v.Held, "snapshot", "snapshots"))
		out = append(out, ansi.Truncate(mark+row, iw, "…"))
	}
	if more := len(e.Versions) - (w.vtop + shown); more > 0 {
		out = append(out, muted.Render(fmt.Sprintf("  … %d more", more)))
	}
	return out
}
