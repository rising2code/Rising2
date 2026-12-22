package r2pkg

import (
	"archive/zip"
	"context"
	"crypto/sha3"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// OnDirty says what to do with files whose content would be lost.
type OnDirty int

const (
	Ask          OnDirty = iota // change nothing, return a *DirtyError with the list
	StashUnknown                // move changed and added files to stash/{date}/, the others are lost
	StashAll                    // also move ignored and removable files there
	Discard                     // they are all lost
)

// Unknown reports whether StashUnknown keeps a file in this state.
func (s State) Unknown() bool { return s == Modified || s == Addition }

// DirtyError means nothing was changed yet: show Files to the user, then call again with
// another OnDirty. Pop and Clear always return it first, maybe with no Files.
type DirtyError struct {
	Files []FileStatus // would be lost
	Plan  *Result      // everything the command would do
}

func (e *DirtyError) Error() string {
	return fmt.Sprintf("%d files would be lost: stash or discard them", len(e.Files))
}

type Action string

const (
	Added   Action = "added"
	Changed Action = "changed"
	Deleted Action = "deleted"
	Kept    Action = "kept" // the package has other content, but the file on disk stays
)

type FileChange struct {
	Path     string
	Action   Action
	From, To string // package and version, or what it was instead
}

type LayerChange struct {
	Name     string
	From, To *Version // nil = not installed
}

// Result is what a command did, or would do.
type Result struct {
	Files   []FileChange
	Layers  []LayerChange
	Stash   string // folder, "" if nothing was stashed
	Stashed int
	// Ignored files that were left alone although they aren't original, and how many of
	// those an installed package has.
	IgnoredLeft, DownloadedIgnoredLeft int
}

func (r *Result) Count(a Action) (n int) {
	for _, f := range r.Files {
		if f.Action == a {
			n++
		}
	}
	return n
}

const warnDownload = 100 << 20

// change describes going from one list of layers to another.
type change struct {
	from, to    []layer
	repair      func(o owned) bool // also restore these if they differ
	replace     bool               // even files marked onlyIfNotExist
	leaveEdited func(o owned) bool // don't delete these if the player changed them
	extra       []FileStatus       // files nobody owns, to delete as well
	left        [2]int             // ignored files left alone: all, downloaded
	confirm     bool               // with Ask, stop even if nothing would be lost
}

type plan struct {
	writes  []owned
	deletes []string
	lose    []FileStatus
	res     *Result
}

const nowhere = "(none)"

func (l layer) label() string { return l.Name + " " + l.Version.String() }

func isNotDir(err error) bool { return errors.Is(err, syscall.ENOTDIR) }

func (m *Manager) plan(c change) (*plan, error) {
	was, err := owners(c.from)
	if err != nil {
		return nil, err
	}
	now, err := owners(c.to)
	if err != nil {
		return nil, err
	}
	// Content that some package has isn't lost when it is overwritten.
	known := map[string][]Props{}
	for _, l := range slices.Concat(c.from, c.to) {
		for _, f := range l.Files {
			known[key(f.Path)] = append(known[key(f.Path)], f.Props.Props)
		}
	}
	p := &plan{res: &Result{Layers: layerChanges(c.from, c.to)}}
	note := func(path string, a Action, from, to string) {
		p.res.Files = append(p.res.Files, FileChange{path, a, from, to})
	}
	origin := func(o owned, had bool, path string, cur *Props) string {
		if !had {
			return unownedOrigin(c.from, path, cur != nil)
		}
		return ownedOrigin(c.from, o, cur)
	}
	losing := func(path string, o owned, had bool, cur Props) {
		if slices.Contains(known[key(path)], cur) {
			return
		}
		s := FileStatus{Path: path, State: Modified, Owner: o.pkg, SizeBytes: cur.SizeBytes}
		if had {
			if ownedIgnored(c.from, o) {
				s.State = Ignored
			}
		} else {
			s.State = unownedState(c.from, path)
		}
		p.lose = append(p.lose, s)
	}

	for _, k := range sortedKeys(now) {
		n := now[k]
		o, had := was[k]
		if had && o.pkg == n.pkg && o.file.Path == n.file.Path && o.file.Props.Props == n.file.Props.Props &&
			(c.repair == nil || !c.repair(n)) {
			continue
		}
		cur, err := m.diskProps(n.file.Path, nil)
		if err != nil {
			return nil, err
		}
		if had && !samePathOnDisk(o.file.Path, n.file.Path) { // only upper/lower case changed
			old, err := m.diskProps(o.file.Path, nil)
			if err != nil {
				return nil, err
			}
			if old != nil {
				losing(o.file.Path, o, true, *old)
				p.deletes = append(p.deletes, o.file.Path)
				note(o.file.Path, Deleted, origin(o, true, o.file.Path, old), nowhere)
			}
		}
		action := Added
		if cur != nil {
			if *cur == n.file.Props.Props {
				continue
			}
			// The untouched file of a package that leaves goes with it, so it doesn't count as existing.
			leaves := had && findLayer(c.to, o.pkg) < 0 && *cur == o.file.Props.Props
			if n.file.Props.OnlyIfNotExist && !c.replace && !leaves {
				note(n.file.Path, Kept, origin(o, had, n.file.Path, cur), "onlyIfNotExist in "+c.to[n.at].label())
				continue
			}
			losing(n.file.Path, o, had, *cur)
			action = Changed
		}
		p.writes = append(p.writes, n)
		note(n.file.Path, action, origin(o, had, n.file.Path, cur), c.to[n.at].label())
	}
	for _, k := range sortedKeys(was) {
		if _, still := now[k]; still {
			continue
		}
		o := was[k]
		cur, err := m.diskProps(o.file.Path, nil)
		if err != nil {
			return nil, err
		}
		if cur == nil {
			continue
		}
		if !slices.Contains(known[k], *cur) {
			if ignore, _, by := ruleFor(c.to, 0, o.file.Path); ignore {
				note(o.file.Path, Kept, origin(o, true, o.file.Path, cur), "ignored in "+by)
				continue
			}
			if c.leaveEdited != nil && c.leaveEdited(o) {
				c.left[0]++
				c.left[1]++
				note(o.file.Path, Kept, origin(o, true, o.file.Path, cur), nowhere)
				continue
			}
		}
		losing(o.file.Path, o, true, *cur)
		p.deletes = append(p.deletes, o.file.Path)
		note(o.file.Path, Deleted, origin(o, true, o.file.Path, cur), nowhere)
	}
	for _, f := range c.extra {
		p.lose = append(p.lose, f)
		p.deletes = append(p.deletes, f.Path)
		note(f.Path, Deleted, unownedOrigin(c.from, f.Path, true), nowhere)
	}
	slices.SortStableFunc(p.res.Files, func(a, b FileChange) int { return strings.Compare(key(a.Path), key(b.Path)) })
	p.res.IgnoredLeft, p.res.DownloadedIgnoredLeft = c.left[0], c.left[1]
	return p, nil
}

func layerChanges(from, to []layer) (out []LayerChange) {
	for _, l := range from {
		if at := findLayer(to, l.Name); at < 0 {
			out = append(out, LayerChange{l.Name, &l.Version, nil})
		} else if to[at].Version != l.Version {
			out = append(out, LayerChange{l.Name, &l.Version, &to[at].Version})
		}
	}
	for _, l := range to {
		if findLayer(from, l.Name) < 0 {
			out = append(out, LayerChange{l.Name, nil, &l.Version})
		}
	}
	return out
}

// ownedOrigin says where the content of a file comes from, for a user to read.
// cur is what is on disk, nil = missing.
func ownedOrigin(layers []layer, o owned, cur *Props) string {
	s := layers[o.at].label()
	switch {
	case cur == nil:
		s += ", missing"
	case *cur != o.file.Props.Props:
		s += ", changed by hand"
	default:
		return s
	}
	if ignore, _, by := ruleFor(layers, o.at, o.file.Path); ignore {
		s += ", ignored in " + by
	}
	return s
}

// unownedOrigin is the same for a path that is in no package's file list. A rule may still cover it.
func unownedOrigin(layers []layer, p string, exists bool) string {
	if !exists {
		return nowhere
	}
	switch ignore, remove, by := ruleFor(layers, 0, p); {
	case ignore:
		return "no exact pkg, ignored in " + by
	case remove:
		return "no exact pkg, removable in " + by
	}
	return "no exact pkg"
}

func unownedState(layers []layer, p string) State {
	if ignore, remove, _ := ruleFor(layers, 0, p); ignore {
		return Ignored
	} else if remove {
		return Removable
	}
	return Addition
}

func (m *Manager) done(r *Result) {
	if m.Changed != nil {
		m.Changed(r)
	}
}

func (m *Manager) apply(ctx context.Context, c change, dirty OnDirty) error {
	p, err := m.plan(c)
	if err != nil {
		return err
	}
	if dirty == Ask && (len(p.lose) > 0 || c.confirm) {
		return &DirtyError{p.lose, p.res}
	}
	writes, deletes := p.writes, p.deletes

	if err := m.checkFree(writes, deletes); err != nil {
		return err
	}
	// Everything is downloaded and checked before the first change in $root.
	defer os.RemoveAll(m.state("tmp"))
	staged, err := m.fetchFiles(ctx, c.to, writes)
	if err != nil {
		return err
	}
	if err := m.saveManifests(c.to); err != nil {
		return err
	}
	err = func() error {
		if err := m.stash(p.lose, dirty, p.res); err != nil {
			return err
		}
		for _, p := range deletes {
			if err := m.deleteFile(p); err != nil {
				return err
			}
		}
		for i, w := range writes {
			dst := m.onDisk(w.file.Path)
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.Rename(staged[i], dst); err != nil {
				return err
			}
		}
		return m.saveInstalled(c.to)
	}()
	if err != nil {
		return fmt.Errorf("stopped in the middle, run the same command again to finish: %w", err)
	}
	m.done(p.res)
	return nil
}

// checkFree finds problems before anything is changed: files in use, or a file where a
// folder must go (and the other way around).
func (m *Manager) checkFree(writes []owned, deletes []string) error {
	gone := map[string]bool{}
	for _, p := range deletes {
		gone[key(p)] = true
		if err := checkUnlocked(m.onDisk(p)); err != nil {
			return err
		}
	}
	for _, w := range writes {
		for d := path.Dir(w.file.Path); d != "."; d = path.Dir(d) {
			st, err := os.Lstat(m.onDisk(d))
			if err == nil && !st.IsDir() && !gone[key(d)] {
				return fmt.Errorf("%s must be a folder, but it is a file or link: move it away first", m.onDisk(d))
			}
		}
		dst := m.onDisk(w.file.Path)
		st, err := os.Lstat(dst)
		if err != nil {
			continue // not there yet
		}
		if st.IsDir() {
			err := filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				rel, err := filepath.Rel(m.Root(), p)
				if err == nil && (d.IsDir() && p == dst || gone[key(filepath.ToSlash(rel))]) {
					return nil
				}
				return fmt.Errorf("%s must be a file, but it is a folder: move it away first", dst)
			})
			if err != nil {
				return err
			}
			continue
		}
		if err := checkUnlocked(dst); err != nil {
			return err
		}
	}
	return nil
}

// checkUnlocked fails if a file can't be replaced, usually because the game is running.
// It also clears the read-only flag, which would block replacing it on Windows.
func checkUnlocked(name string) error {
	st, err := os.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) || isNotDir(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return nil
	}
	if st.Mode().Perm()&0o200 == 0 {
		if err := os.Chmod(name, st.Mode().Perm()|0o200); err != nil {
			return err
		}
	}
	if err := tryReplace(name); err != nil {
		return fmt.Errorf("can't change %s, is the game running? %w", name, err)
	}
	return nil
}

// deleteFile removes a file and the folders that become empty.
func (m *Manager) deleteFile(p string) error {
	if err := os.Remove(m.onDisk(p)); err != nil && !errors.Is(err, fs.ErrNotExist) && !isNotDir(err) {
		return err
	}
	for d := path.Dir(p); d != "."; d = path.Dir(d) {
		if os.Remove(m.onDisk(d)) != nil { // not empty
			break
		}
	}
	return nil
}

// stash moves the files that dirty wants to keep.
func (m *Manager) stash(files []FileStatus, dirty OnDirty, res *Result) error {
	files = slices.DeleteFunc(slices.Clone(files), func(f FileStatus) bool {
		return dirty != StashAll && !(dirty == StashUnknown && f.State.Unknown())
	})
	if len(files) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Join(m.Base, stashName), 0o755); err != nil {
		return err
	}
	base := filepath.Join(m.Base, stashName, time.Now().Format("2006-01-02_150405"))
	dir := base
	for i := 2; ; i++ {
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
		dir = base + "_" + strconv.Itoa(i)
	}
	res.Stash, res.Stashed = dir, len(files)
	for _, f := range files {
		dst := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.Rename(m.onDisk(f.Path), dst); err != nil {
			return err
		}
	}
	return nil
}

// ---------- Downloading ----------

// fetchFiles downloads the packages that own the given files and extracts only those.
// It returns where each one was put.
func (m *Manager) fetchFiles(ctx context.Context, layers []layer, files []owned) ([]string, error) {
	if len(files) == 0 {
		return nil, nil
	}
	if err := m.needStore(); err != nil {
		return nil, err
	}
	tmp := m.state("tmp")
	if err := os.RemoveAll(tmp); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return nil, err
	}
	need := map[int]map[string]int{} // layer -> path -> index in files
	for i, f := range files {
		if need[f.at] == nil {
			need[f.at] = map[string]int{}
		}
		need[f.at][f.file.Path] = i
	}
	var total int64
	for at := range need {
		total += layers[at].Zip.SizeBytes
	}
	if total > warnDownload {
		m.warn("Warning: this downloads %d MB", total>>20)
	}
	out := make([]string, len(files))
	for i := range out {
		out[i] = filepath.Join(tmp, "f"+strconv.Itoa(i))
	}
	for at, l := range layers {
		if need[at] == nil {
			continue
		}
		if err := m.fetchZip(ctx, l, need[at], out); err != nil {
			return nil, fmt.Errorf("%s %s: %w", l.Name, l.Version, err)
		}
	}
	return out, nil
}

func (m *Manager) fetchZip(ctx context.Context, l layer, need map[string]int, out []string) error {
	name := m.state("tmp", "files.zip")
	defer os.Remove(name)
	f, err := os.Create(name)
	if err != nil {
		return err
	}
	defer f.Close()
	r, err := m.Store.Get(ctx, zipPath(l.Name, l.Version))
	if err != nil {
		return err
	}
	defer r.Close()
	sum := sha3.New384()
	src := &progressReader{r: io.LimitReader(r, l.Zip.SizeBytes+1), ctx: ctx, report: func(n int64) {
		if m.Progress != nil {
			m.Progress(l.Name, n, l.Zip.SizeBytes)
		}
	}}
	n, err := io.CopyBuffer(struct{ io.Writer }{io.MultiWriter(f, sum)}, src, make([]byte, 256<<10))
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	if n != l.Zip.SizeBytes || hex.EncodeToString(sum.Sum(nil)) != l.Zip.SHA3 {
		return errors.New("the downloaded zip is damaged (sha3 doesn't match)")
	}
	z, err := zip.NewReader(f, n)
	if err != nil {
		return err
	}
	if err := checkZipList(z, l.Manifest); err != nil {
		return err
	}
	for _, e := range z.File {
		if i, ok := need[e.Name]; ok {
			if err := extract(e, out[i]); err != nil {
				return fmt.Errorf("extract %s: %w", e.Name, err)
			}
		}
	}
	return nil
}

func extract(e *zip.File, dst string) error {
	r, err := e.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r) // checks the size and CRC at the end
	if e := w.Close(); err == nil {
		err = e
	}
	return err
}

type progressReader struct {
	r      io.Reader
	ctx    context.Context
	n      int64
	report func(n int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	if err := p.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := p.r.Read(b)
	p.n += int64(n)
	p.report(p.n)
	return n, err
}

// ---------- Commands ----------

// Download installs one package, or moves it to another version. ver nil = latest.
// Its dependencies must already be there. Repeating it repairs the package's files.
func (m *Manager) Download(ctx context.Context, name string, ver *Version, d OnDirty) error {
	return m.install(ctx, name, ver, false, d)
}

// DownloadTree also installs what the package depends on.
func (m *Manager) DownloadTree(ctx context.Context, name string, ver *Version, d OnDirty) error {
	return m.install(ctx, name, ver, true, d)
}

// Update moves an installed package to the latest version, keeping its layer.
func (m *Manager) Update(ctx context.Context, name string, d OnDirty) error {
	layers, err := m.layers()
	if err != nil {
		return err
	}
	at := findLayer(layers, name)
	if at < 0 {
		return notInstalled(layers, name)
	}
	x, err := m.DownloadManifest(ctx)
	if err != nil {
		return err
	}
	if p := x.Package(name); p == nil {
		return noSuchPackage(x, name)
	} else if p.Latest().Compare(layers[at].Version) <= 0 {
		m.done(&Result{})
		return nil
	}
	return m.install(ctx, name, nil, true, d)
}

func (m *Manager) install(ctx context.Context, name string, ver *Version, tree bool, d OnDirty) error {
	from, err := m.layers()
	if err != nil {
		return err
	}
	to, err := m.resolve(ctx, from, name, ver, tree)
	if err != nil {
		return err
	}
	return m.apply(ctx, change{from: from, to: to, repair: func(o owned) bool { return o.pkg == name }}, d)
}

// Reset restores one file, even an ignored one. pkg "" = whoever owns it. latest asks for
// the newest version instead of the installed one.
func (m *Manager) Reset(ctx context.Context, file, pkg string, latest bool, d OnDirty) error {
	layers, err := m.layers()
	if err != nil {
		return err
	}
	own, err := owners(layers)
	if err != nil {
		return err
	}
	k := key(strings.ReplaceAll(file, `\`, "/"))
	o, ok := own[k]
	if !ok {
		return fmt.Errorf("can't reset %s: no installed package has it", file)
	}
	if pkg != "" && pkg != o.pkg {
		return fmt.Errorf("%s belongs to %s, which is above %s", file, o.pkg, pkg)
	}
	if latest {
		x, err := m.DownloadManifest(ctx)
		if err != nil {
			return err
		}
		if p := x.Package(o.pkg); p != nil && p.Latest().Compare(layers[o.at].Version) > 0 {
			return fmt.Errorf("%s %s is installed and %s is available: use update, or the file won't match its package",
				o.pkg, layers[o.at].Version, p.Latest())
		}
	}
	return m.apply(ctx, change{from: layers, to: layers, replace: true, repair: func(o owned) bool { return key(o.file.Path) == k }}, d)
}

// ResetAll restores every changed or missing file and removes files nobody owns. Ignored
// files stay, unless ig includes them: then those a package has are restored, the others removed.
func (m *Manager) ResetAll(ctx context.Context, d OnDirty, ig IgnoredScope) error {
	layers, err := m.layers()
	if err != nil {
		return err
	}
	own, err := owners(layers)
	if err != nil {
		return err
	}
	c := change{from: layers, to: layers, replace: true}
	c.repair = func(o owned) bool { return ig != KeepIgnored || !ownedIgnored(layers, o) }
	for _, o := range own {
		if c.repair(o) {
			continue
		}
		cur, err := m.diskProps(o.file.Path, nil)
		if err != nil {
			return err
		}
		if cur == nil || *cur != o.file.Props.Props {
			c.left[0]++
			c.left[1]++
		}
	}
	extra, err := m.unowned(layers, own)
	if err != nil {
		return err
	}
	for _, f := range extra {
		if f.State == Ignored && ig != AllIgnored {
			c.left[0]++
		} else {
			c.extra = append(c.extra, f)
		}
	}
	return m.apply(ctx, c, d)
}

// Pop removes the top layer and restores what it shadowed. With Ask it always returns a
// *DirtyError, so the user sees which layer it is and confirms.
func (m *Manager) Pop(ctx context.Context, d OnDirty, ig IgnoredScope) error {
	c, err := m.popChange(ig)
	if err != nil {
		return err
	}
	return m.apply(ctx, c, d)
}

func (m *Manager) popChange(ig IgnoredScope) (change, error) {
	layers, err := m.layers()
	if err != nil {
		return change{}, err
	}
	if len(layers) == 0 {
		return change{}, errors.New("nothing is installed")
	}
	c, err := m.deleteChange(layers, layers[len(layers)-1].Name, ig)
	c.confirm = true
	return c, err
}

// Top returns the top layer and what Pop would do. It changes nothing.
func (m *Manager) Top(ig IgnoredScope) (*Manifest, *Result, error) {
	c, err := m.popChange(ig)
	if err != nil {
		return nil, nil, err
	}
	p, err := m.plan(c)
	if err != nil {
		return nil, nil, err
	}
	return c.from[len(c.from)-1].Manifest, p.res, nil
}

// Delete removes a package from any layer. Refused while another package needs it. Ignored
// files the player changed or made stay, unless ig includes them.
func (m *Manager) Delete(ctx context.Context, name string, d OnDirty, ig IgnoredScope) error {
	layers, err := m.layers()
	if err != nil {
		return err
	}
	c, err := m.deleteChange(layers, name, ig)
	if err != nil {
		return err
	}
	return m.apply(ctx, c, d)
}

func (m *Manager) deleteChange(layers []layer, name string, ig IgnoredScope) (change, error) {
	at := findLayer(layers, name)
	if at < 0 {
		return change{}, notInstalled(layers, name)
	}
	for _, l := range layers {
		if dependsOn(l, name) {
			return change{}, fmt.Errorf("%s needs %s, remove it first", l.Name, name)
		}
	}
	c := change{from: layers, to: slices.Delete(slices.Clone(layers), at, at+1)}
	c.leaveEdited = func(o owned) bool { return ig == KeepIgnored && ownedIgnored(layers, o) }
	own, err := owners(layers)
	if err != nil {
		return change{}, err
	}
	extra, err := m.unowned(layers, own)
	if err != nil {
		return change{}, err
	}
	for _, f := range extra { // files that only this package's rules ignored
		if f.State != Ignored || unownedState(c.to, f.Path) == Ignored {
			continue
		}
		if ig == AllIgnored {
			c.extra = append(c.extra, f)
		} else {
			c.left[0]++
		}
	}
	return c, nil
}

// Clear deletes everything in $root and forgets all layers. With Ask it always returns a
// *DirtyError (maybe with no files), so the user confirms first.
func (m *Manager) Clear(d OnDirty) error {
	layers, err := m.layers()
	if err != nil {
		m.warn("Warning: can't read what is installed (%v), so every file counts as changed", err)
		layers = nil
	}
	own, err := owners(layers)
	if err != nil {
		return err
	}
	var lose []FileStatus
	var all []string
	res := &Result{Layers: layerChanges(layers, nil)}
	if err := m.walk(func(p string, size int64) {
		all = append(all, p)
		lose = append(lose, FileStatus{Path: p, SizeBytes: size})
	}); err != nil {
		return err
	}
	keep := lose[:0]
	for _, f := range lose {
		o, ok := own[key(f.Path)]
		if ok {
			cur, err := m.diskProps(f.Path, &o.file.Props.SizeBytes)
			if err != nil {
				return err
			}
			if cur == nil {
				continue // just deleted by someone else
			}
			res.Files = append(res.Files, FileChange{f.Path, Deleted, ownedOrigin(layers, o, cur), nowhere})
			if *cur == o.file.Props.Props {
				continue
			}
			f.Owner, f.State = o.pkg, Modified
			if ownedIgnored(layers, o) {
				f.State = Ignored
			}
		} else {
			res.Files = append(res.Files, FileChange{f.Path, Deleted, unownedOrigin(layers, f.Path, true), nowhere})
			f.State, f.Hint = unownedState(layers, f.Path), hintFor(layers, f.Path)
		}
		keep = append(keep, f)
	}
	if d == Ask {
		return &DirtyError{keep, res}
	}
	for _, p := range all {
		if err := checkUnlocked(m.onDisk(p)); err != nil {
			return err
		}
	}
	if err := m.stash(keep, d, res); err != nil {
		return err
	}
	entries, err := os.ReadDir(m.Root())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(m.Root(), e.Name())); err != nil {
			return err
		}
	}
	if err := m.saveInstalled(nil); err != nil {
		return err
	}
	m.done(res)
	return nil
}

// StashFolder is one stash, named after the date it was made.
type StashFolder struct {
	Name      string
	Files     int
	SizeBytes int64
}

// Stashes lists the stashes, oldest first.
func (m *Manager) Stashes() ([]StashFolder, error) {
	base := filepath.Join(m.Base, stashName)
	entries, err := os.ReadDir(base)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []StashFolder
	for _, e := range entries {
		s := StashFolder{Name: e.Name()}
		err := filepath.WalkDir(filepath.Join(base, e.Name()), func(_ string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			info, err := d.Info()
			if err == nil {
				s.Files++
				s.SizeBytes += info.Size()
			}
			return err
		})
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// ClearStash deletes all stashes. It doesn't ask: show Stashes to the user first.
func (m *Manager) ClearStash() error { return os.RemoveAll(filepath.Join(m.Base, stashName)) }
