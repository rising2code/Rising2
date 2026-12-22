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
	Ask     OnDirty = iota // change nothing, return a *DirtyError with the list
	Stash                  // move them to stash/{date}/, then continue
	Discard                // continue, they are lost
)

// DirtyError means nothing was changed yet: show Files to the user, then call again with
// Stash or Discard.
type DirtyError struct{ Files []FileStatus }

func (e *DirtyError) Error() string {
	return fmt.Sprintf("%d changed or added files would be lost: stash or discard them", len(e.Files))
}

const warnDownload = 100 << 20

// change describes going from one list of layers to another.
type change struct {
	from, to []layer
	repair   func(o owned) bool // also restore these if they differ
	force    string             // key of one file to restore even if ignored
	extra    []FileStatus       // files nobody owns, to delete as well
}

func isNotDir(err error) bool { return errors.Is(err, syscall.ENOTDIR) }

func (m *Manager) apply(ctx context.Context, c change, dirty OnDirty) error {
	was, err := owners(c.from)
	if err != nil {
		return err
	}
	now, err := owners(c.to)
	if err != nil {
		return err
	}
	// Content that some package has isn't lost when it is overwritten.
	known := map[string][]Props{}
	for _, l := range slices.Concat(c.from, c.to) {
		for _, f := range l.Files {
			known[key(f.Path)] = append(known[key(f.Path)], f.Props)
		}
	}
	var (
		writes  []owned
		deletes []string
		lose    []FileStatus
	)
	losing := func(p, owner string, cur Props) {
		if cur.SizeBytes == 0 || slices.Contains(known[key(p)], cur) {
			return
		}
		state := Modified
		if owner == "" {
			state = Addition
		}
		lose = append(lose, FileStatus{Path: p, State: state, Owner: owner, SizeBytes: cur.SizeBytes})
	}

	for _, k := range sortedKeys(now) {
		n := now[k]
		o, had := was[k]
		if had && o.pkg == n.pkg && o.file == n.file && k != c.force && (c.repair == nil || !c.repair(n)) {
			continue
		}
		cur, err := m.diskProps(n.file.Path, nil)
		if err != nil {
			return err
		}
		if had && !samePathOnDisk(o.file.Path, n.file.Path) { // only upper/lower case changed
			old, err := m.diskProps(o.file.Path, nil)
			if err != nil {
				return err
			}
			if old != nil {
				losing(o.file.Path, o.pkg, *old)
				deletes = append(deletes, o.file.Path)
			}
		}
		if cur != nil {
			if *cur == n.file.Props {
				continue
			}
			if k != c.force && ownedIgnored(c.to, n) && !(had && o.pkg != n.pkg && *cur == o.file.Props) {
				continue // it's the player's now
			}
			losing(n.file.Path, o.pkg, *cur)
		}
		writes = append(writes, n)
	}
	for _, k := range sortedKeys(was) {
		if _, still := now[k]; still {
			continue
		}
		o := was[k]
		cur, err := m.diskProps(o.file.Path, nil)
		if err != nil {
			return err
		}
		if cur == nil {
			continue
		}
		if ignore, _ := ruleFor(c.to, 0, o.file.Path); ignore && !slices.Contains(known[k], *cur) {
			continue
		}
		losing(o.file.Path, o.pkg, *cur)
		deletes = append(deletes, o.file.Path)
	}
	for _, f := range c.extra {
		if f.State != Removable && f.SizeBytes > 0 {
			lose = append(lose, f)
		}
		deletes = append(deletes, f.Path)
	}
	if len(lose) > 0 && dirty == Ask {
		return &DirtyError{lose}
	}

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
		if dirty == Stash {
			if err := m.stash(lose); err != nil {
				return err
			}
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

func (m *Manager) stash(files []FileStatus) error {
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
		return fmt.Errorf("%s isn't installed", name)
	}
	x, err := m.DownloadManifest(ctx)
	if err != nil {
		return err
	}
	if p := x.Package(name); p == nil {
		return fmt.Errorf("there is no package called %q", name)
	} else if p.Latest().Compare(layers[at].Version) <= 0 {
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
		return fmt.Errorf("no installed package has %s", file)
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
	return m.apply(ctx, change{from: layers, to: layers, force: k}, d)
}

// ResetAll restores every changed or missing file and moves out files nobody owns.
// Ignored files stay.
func (m *Manager) ResetAll(ctx context.Context, d OnDirty) error {
	layers, err := m.layers()
	if err != nil {
		return err
	}
	own, err := owners(layers)
	if err != nil {
		return err
	}
	extra, err := m.unowned(layers, own)
	if err != nil {
		return err
	}
	extra = slices.DeleteFunc(extra, func(f FileStatus) bool { return f.State == Ignored })
	return m.apply(ctx, change{from: layers, to: layers, extra: extra, repair: func(owned) bool { return true }}, d)
}

// Pop removes the top layer and restores what it shadowed.
func (m *Manager) Pop(ctx context.Context, d OnDirty) error {
	layers, err := m.layers()
	if err != nil {
		return err
	}
	if len(layers) == 0 {
		return errors.New("nothing is installed")
	}
	return m.Delete(ctx, layers[len(layers)-1].Name, d)
}

// Delete removes a package from any layer. Refused while another package needs it.
func (m *Manager) Delete(ctx context.Context, name string, d OnDirty) error {
	layers, err := m.layers()
	if err != nil {
		return err
	}
	at := findLayer(layers, name)
	if at < 0 {
		return fmt.Errorf("%s isn't installed", name)
	}
	for _, l := range layers {
		if dependsOn(l, name) {
			return fmt.Errorf("%s needs %s, remove it first", l.Name, name)
		}
	}
	return m.apply(ctx, change{from: layers, to: slices.Delete(slices.Clone(layers), at, at+1)}, d)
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
	if err := m.walk(func(p string, size int64) {
		all = append(all, p)
		if size > 0 {
			lose = append(lose, FileStatus{Path: p, SizeBytes: size})
		}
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
			if cur != nil && *cur == o.file.Props {
				continue
			}
			f.Owner, f.State = o.pkg, Modified
			if ownedIgnored(layers, o) {
				f.State = Ignored
			}
		} else {
			f.State, f.Hint = Addition, hintFor(layers, f.Path)
			if ignore, remove := ruleFor(layers, 0, f.Path); ignore {
				f.State = Ignored
			} else if remove {
				continue
			}
		}
		keep = append(keep, f)
	}
	if d == Ask {
		return &DirtyError{keep}
	}
	for _, p := range all {
		if err := checkUnlocked(m.onDisk(p)); err != nil {
			return err
		}
	}
	if d == Stash {
		if err := m.stash(keep); err != nil {
			return err
		}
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
	return m.saveInstalled(nil)
}

// ClearStash deletes all stashes.
func (m *Manager) ClearStash() error { return os.RemoveAll(filepath.Join(m.Base, stashName)) }
