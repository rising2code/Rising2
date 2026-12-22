package r2pkg

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

type State string

const (
	OK        State = "ok"        // matches its owner
	Shadowed  State = "shadowed"  // a higher package owns this path
	Ignored   State = "ignored"   // covered by an ignore rule
	Modified  State = "modified"  // owned, content differs
	Missing   State = "missing"   // owned, not on disk
	Removable State = "removable" // not owned, covered by a remove rule
	Addition  State = "addition"  // not owned, no rule
)

// Clean reports whether a file in this state is as it should be.
func (s State) Clean() bool { return s == OK || s == Shadowed || s == Ignored }

type FileStatus struct {
	Path      string
	State     State
	Owner     string   // package that owns it, "" if none
	ClaimedBy []string // every package that has it, bottom first
	Hint      string   // for files nobody owns
	SizeBytes int64    // on disk
}

type Report struct{ Files []FileStatus }

func (r *Report) Clean() bool { return len(r.Dirty()) == 0 }

func (r *Report) Dirty() (out []FileStatus) {
	for _, f := range r.Files {
		if !f.State.Clean() {
			out = append(out, f)
		}
	}
	return out
}

func (r *Report) Count(s State) (n int) {
	for _, f := range r.Files {
		if f.State == s {
			n++
		}
	}
	return n
}

// IgnoredScope says which ignored files a function also looks at.
type IgnoredScope int

const (
	KeepIgnored       IgnoredScope = iota // none
	DownloadedIgnored                     // those an installed package has, e.g. the settings
	AllIgnored                            // also those the game or player made, e.g. screenshots
)

// Verify checks the files of one installed package. No network.
func (m *Manager) Verify(name string, ig IgnoredScope) (*Report, error) {
	return m.verify([]string{name}, false, ig)
}

// VerifyTree also checks everything the package depends on.
func (m *Manager) VerifyTree(name string, ig IgnoredScope) (*Report, error) {
	return m.verify([]string{name}, true, ig)
}

// VerifyAll checks every package and also finds files that belong to none.
func (m *Manager) VerifyAll(ig IgnoredScope) (*Report, error) { return m.verify(nil, false, ig) }

func (m *Manager) verify(names []string, tree bool, ig IgnoredScope) (*Report, error) {
	layers, err := m.layers()
	if err != nil {
		return nil, err
	}
	all := names == nil
	for i := 0; i < len(names); i++ { // names grows while we walk the tree
		at := findLayer(layers, names[i])
		if at < 0 {
			return nil, notInstalled(layers, names[i])
		}
		if tree {
			for _, d := range layers[at].DependsOn {
				if !slices.Contains(names, d.Name) {
					names = append(names, d.Name)
				}
			}
		}
	}
	own, err := owners(layers)
	if err != nil {
		return nil, err
	}

	claims := map[string][]string{}
	for _, l := range layers {
		for _, f := range l.Files {
			claims[key(f.Path)] = append(claims[key(f.Path)], l.Name)
		}
	}
	r := &Report{}
	var check []File // parallel to toCheck
	var toCheck []int
	for _, k := range sortedKeys(own) {
		o := own[k]
		wanted := all || slices.Contains(names, o.pkg)
		if !wanted {
			if slices.ContainsFunc(claims[k], func(c string) bool { return slices.Contains(names, c) }) {
				r.Files = append(r.Files, FileStatus{Path: o.file.Path, State: Shadowed, Owner: o.pkg, ClaimedBy: claims[k]})
			}
			continue
		}
		s := FileStatus{Path: o.file.Path, Owner: o.pkg, ClaimedBy: claims[k], State: Ignored}
		if ig != KeepIgnored || !ownedIgnored(layers, o) {
			check = append(check, o.file)
			toCheck = append(toCheck, len(r.Files))
		}
		r.Files = append(r.Files, s)
	}
	if err := m.checkFiles(check, func(i int, cur *Props) {
		f := &r.Files[toCheck[i]]
		switch {
		case cur == nil:
			f.State = Missing
		case *cur == check[i].Props.Props:
			f.State, f.SizeBytes = OK, cur.SizeBytes
		default:
			f.State, f.SizeBytes = Modified, cur.SizeBytes
		}
	}); err != nil {
		return nil, err
	}
	if all {
		extra, err := m.unowned(layers, own)
		if err != nil {
			return nil, err
		}
		for _, f := range extra {
			if f.State == Ignored && ig == AllIgnored {
				f.State = Addition
			}
			r.Files = append(r.Files, f)
		}
	}
	// Extra files in level folders can block joining a server, so they come first.
	slices.SortStableFunc(r.Files, func(a, b FileStatus) int {
		rank := func(f FileStatus) int {
			if f.State == Addition && strings.HasPrefix(key(f.Path), "data/levels/") {
				return 0
			}
			return 1
		}
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(key(a.Path), key(b.Path)))
	})
	return r, nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// checkFiles hashes files a few at a time. done gets nil for a missing file. A file with
// the wrong size isn't read; its Props then have no CRC.
func (m *Manager) checkFiles(files []File, done func(i int, cur *Props)) error {
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		fail error
		jobs = make(chan int)
	)
	for range min(4, runtime.NumCPU()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				cur, err := m.diskProps(files[i].Path, &files[i].Props.SizeBytes)
				mu.Lock()
				if err != nil {
					fail = cmp.Or(fail, err)
				} else {
					done(i, cur)
				}
				mu.Unlock()
			}
		}()
	}
	for i := range files {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return fail
}

// diskProps returns nil if there is no plain file at p. If size is given and differs, the
// content isn't read.
func (m *Manager) diskProps(p string, size *int64) (*Props, error) {
	name := m.onDisk(p)
	st, err := os.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) || isNotDir(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		if st.IsDir() {
			return nil, nil
		}
		return &Props{SizeBytes: st.Size()}, nil
	}
	if size != nil && *size != st.Size() {
		return &Props{SizeBytes: st.Size()}, nil
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cur, err := copyProps(io.Discard, f)
	return &cur, err
}

// unowned lists files on disk that no package has.
func (m *Manager) unowned(layers []layer, own map[string]owned) (out []FileStatus, err error) {
	err = m.walk(func(p string, size int64) {
		if o, ok := own[key(p)]; ok && (samePathOnDisk(o.file.Path, p)) {
			return
		}
		s := FileStatus{Path: p, State: Addition, Hint: hintFor(layers, p), SizeBytes: size}
		if ignore, remove, _ := ruleFor(layers, 0, p); ignore {
			s.State = Ignored
		} else if remove {
			s.State = Removable
		}
		out = append(out, s)
	})
	return out, err
}

// samePathOnDisk: on Linux, Map.n2 and map.n2 are two files; on Windows they are one.
func samePathOnDisk(a, b string) bool {
	return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

// walk visits everything under $root that isn't a folder.
func (m *Manager) walk(visit func(path string, size int64)) error {
	root := m.Root()
	if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil // a log that was just deleted
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		visit(filepath.ToSlash(rel), info.Size())
		return nil
	})
}
