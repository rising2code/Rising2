package r2pkg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Everything lives next to the exe, in one base folder.
const (
	RootName  = "Rising2-data" // $root: only files from packages (and what the game writes)
	stateName = ".r2pkg"
	stashName = "stash"
)

// Manager works on one base folder.
type Manager struct {
	Base  string
	Store Store // may be nil for functions that don't download

	// Warn gets messages the user should see. Optional.
	Warn func(msg string)
	// Progress is called while a package downloads. Optional.
	Progress func(pkg string, done, total int64)
	// Changed gets what a command did, after it finished. Optional.
	Changed func(*Result)
}

// ExeFolder is the default base folder: where the running exe is.
func ExeFolder() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	return filepath.Dir(exe), nil
}

func (m *Manager) Root() string { return filepath.Join(m.Base, RootName) }

func (m *Manager) state(parts ...string) string {
	return filepath.Join(append([]string{m.Base, stateName}, parts...)...)
}

// onDisk is the real location of a path from a manifest.
func (m *Manager) onDisk(p string) string { return filepath.Join(m.Root(), filepath.FromSlash(p)) }

func (m *Manager) warn(format string, a ...any) {
	if m.Warn != nil {
		m.Warn(fmt.Sprintf(format, a...))
	}
}

// ---------- Installed layers ----------

// layer is an installed (or about to be installed) package.
type layer struct {
	*Manifest
	raw []byte // manifest.yaml as downloaded
}

func (m *Manager) layerManifestFile(name string, v Version) string {
	return m.state("manifests", name, v.String()+".yaml")
}

// Installed lists the installed packages, bottom layer first.
func (m *Manager) Installed() ([]InstalledLayer, error) {
	b, err := os.ReadFile(m.state("installed.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f installedFile
	if err := decodeYAML(b, false, &f); err != nil {
		return nil, fmt.Errorf("installed.yaml: %w", err)
	}
	seen := map[string]bool{}
	for _, l := range f.Layers {
		if err := checkName(l.Name); err != nil || seen[l.Name] {
			return nil, fmt.Errorf("installed.yaml: bad or repeated package %q", l.Name)
		}
		seen[l.Name] = true
	}
	return f.Layers, nil
}

func (m *Manager) layers() ([]layer, error) {
	list, err := m.Installed()
	if err != nil {
		return nil, err
	}
	var out []layer
	for _, l := range list {
		raw, err := os.ReadFile(m.layerManifestFile(l.Name, l.Version))
		if err != nil {
			return nil, err
		}
		man, err := parseManifest(raw, l.Name, l.Version, false)
		if err != nil {
			return nil, err
		}
		out = append(out, layer{man, raw})
	}
	return out, nil
}

func (m *Manager) saveManifests(layers []layer) error {
	for _, l := range layers {
		if err := writeFileAtomic(m.layerManifestFile(l.Name, l.Version), bytes.NewReader(l.raw)); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) saveInstalled(layers []layer) error {
	list := []InstalledLayer{}
	keep := map[string]bool{}
	for _, l := range layers {
		list = append(list, InstalledLayer{l.Name, l.Version})
		keep[m.layerManifestFile(l.Name, l.Version)] = true
	}
	if err := writeFileAtomic(m.state("installed.yaml"), bytes.NewReader(formatInstalled(list))); err != nil {
		return err
	}
	// Manifests of versions that are no longer installed. Leftovers do no harm.
	old, _ := filepath.Glob(m.state("manifests", "*", "*.yaml"))
	for _, f := range old {
		if !keep[f] {
			os.Remove(f)
			os.Remove(filepath.Dir(f)) // only if empty
		}
	}
	return nil
}

func findLayer(layers []layer, name string) int {
	return slices.IndexFunc(layers, func(l layer) bool { return l.Name == name })
}

// ---------- Who owns which file ----------

type owned struct {
	at   int // layer number
	pkg  string
	file File
}

// owners maps key(path) to the highest layer that has the file.
func owners(layers []layer) (map[string]owned, error) {
	out := map[string]owned{}
	for i, l := range layers {
		for _, f := range l.Files {
			out[key(f.Path)] = owned{i, l.Name, f}
		}
	}
	for _, o := range out {
		k := key(o.file.Path)
		for i, c := range k {
			if c != '/' {
				continue
			}
			if p, clash := out[k[:i]]; clash {
				return nil, fmt.Errorf("%s has the file %s, but %s needs a folder with that name", p.pkg, p.file.Path, o.pkg)
			}
		}
	}
	return out, nil
}

// ruleFor finds the ignore or remove rule that covers a path. The highest package with a matching rule
// decides. For an owned file, packages below its owner have no say: from is the owner's
// layer, or 0 for files nobody owns. by is the package and version that has the rule.
func ruleFor(layers []layer, from int, p string) (ignore, remove bool, by string) {
	for i := len(layers) - 1; i >= from; i-- {
		if matchRule(layers[i].Ignore, p) != nil {
			return true, false, layers[i].label()
		}
		if matchRule(layers[i].Remove, p) != nil {
			return false, true, layers[i].label()
		}
	}
	return false, false, ""
}

func ownedIgnored(layers []layer, o owned) bool {
	ignore, _, _ := ruleFor(layers, o.at, o.file.Path)
	return ignore
}

func hintFor(layers []layer, p string) string {
	for i := len(layers) - 1; i >= 0; i-- {
		for _, rules := range [][]Rule{layers[i].Hint, layers[i].Ignore, layers[i].Remove} {
			if r := matchRule(rules, p); r != nil {
				return r.Text
			}
		}
	}
	return ""
}

// ---------- Manifests from the store ----------

func (m *Manager) needStore() error {
	if m.Store == nil {
		return errors.New("no package store is set")
	}
	return nil
}

// DownloadManifest fetches Packages.yaml: everything that is available.
func (m *Manager) DownloadManifest(ctx context.Context) (*Index, error) {
	if err := m.needStore(); err != nil {
		return nil, err
	}
	return getIndex(ctx, m.Store)
}

// DownloadPkgManifest fetches and checks one manifest. ver nil = latest.
func (m *Manager) DownloadPkgManifest(ctx context.Context, name string, ver *Version) (*Manifest, error) {
	x, err := m.DownloadManifest(ctx)
	if err != nil {
		return nil, err
	}
	l, err := m.fetchLayer(ctx, x, name, ver)
	return l.Manifest, err
}

func (m *Manager) fetchLayer(ctx context.Context, x *Index, name string, ver *Version) (layer, error) {
	p := x.Package(name)
	if p == nil {
		return layer{}, noSuchPackage(x, name)
	}
	v := p.Latest()
	if ver != nil {
		v = *ver
	}
	entry := p.find(v)
	if entry == nil {
		return layer{}, fmt.Errorf("%s has no version %s", name, v)
	}
	raw, err := getSmall(ctx, m.Store, manifestPath(name, v))
	if err != nil {
		return layer{}, err
	}
	if sha3Hex(raw) != entry.SHA3 {
		return layer{}, fmt.Errorf("manifest of %s %s doesn't match the sha3 in Packages.yaml", name, v)
	}
	man, err := parseManifest(raw, name, v, false)
	return layer{man, raw}, err
}

// ---------- Dependencies ----------

// resolve returns the layers after installing name at ver (nil = latest). With tree,
// missing dependencies are added and installed ones that don't fit are moved to a
// version that does; without it, both are errors.
func (m *Manager) resolve(ctx context.Context, installed []layer, name string, ver *Version, tree bool) ([]layer, error) {
	x, err := m.DownloadManifest(ctx)
	if err != nil {
		return nil, err
	}
	target, err := m.fetchLayer(ctx, x, name, ver)
	if err != nil {
		return nil, err
	}
	plan := map[string]layer{}
	var order []string // stable, so results don't depend on map order
	add := func(l layer) {
		if _, ok := plan[l.Name]; !ok {
			order = append(order, l.Name)
		}
		plan[l.Name] = l
	}
	for _, l := range installed {
		add(l)
	}
	add(target)

	for round := 0; ; round++ {
		by, dep, ok := unmet(plan, order)
		if ok {
			break
		}
		if round > 200 {
			return nil, fmt.Errorf("can't find versions that fit together (stuck at %s, needed by %s)", dep, by)
		}
		have, exists := plan[dep.Name]
		if dep.Name == name {
			return nil, fmt.Errorf("%s needs %s, so %s %s can't be installed", by, dep, name, have.Version)
		}
		if !tree {
			if exists {
				return nil, fmt.Errorf("%s needs %s, but %s is installed", by, dep, have.Version)
			}
			return nil, fmt.Errorf("%s needs %s, which isn't installed (downloadTree gets it too)", by, dep)
		}
		l, err := m.fetchBest(ctx, x, dep.Name, plan, order)
		if err != nil {
			return nil, err
		}
		add(l)
	}

	// Drop packages that were only needed by a version we moved away from.
	reach := map[string]bool{}
	var visit func(n string, path []string) error
	visit = func(n string, path []string) error {
		if slices.Contains(path, n) {
			return fmt.Errorf("packages depend on each other in a circle: %s", strings.Join(append(path, n), " > "))
		}
		if reach[n] {
			return nil
		}
		for _, d := range plan[n].DependsOn {
			if err := visit(d.Name, append(path, n)); err != nil {
				return err
			}
		}
		reach[n] = true
		return nil
	}
	for _, l := range append(slices.Clone(installed), target) {
		if err := visit(l.Name, nil); err != nil {
			return nil, err
		}
	}

	// Installed packages keep their place, a new target goes on top, and each new
	// dependency directly below the lowest package that needs it.
	var out []layer
	for _, l := range installed {
		out = append(out, plan[l.Name])
	}
	if findLayer(out, name) < 0 {
		out = append(out, target)
	}
	for len(out) < len(reach) {
		for _, n := range order {
			if !reach[n] || findLayer(out, n) >= 0 {
				continue
			}
			at, waiting := len(out), false
			for _, other := range order {
				if !reach[other] || !dependsOn(plan[other], n) {
					continue
				}
				if i := findLayer(out, other); i < 0 {
					waiting = true // place whoever needs it first
				} else {
					at = min(at, i)
				}
			}
			if !waiting {
				out = slices.Insert(out, at, plan[n])
			}
		}
	}
	return out, nil
}

func dependsOn(l layer, name string) bool {
	return slices.ContainsFunc(l.DependsOn, func(d Dependency) bool { return d.Name == name })
}

// unmet finds a dependency that is missing or has the wrong version.
func unmet(plan map[string]layer, order []string) (by string, dep Dependency, ok bool) {
	for _, n := range order {
		for _, d := range plan[n].DependsOn {
			if l, have := plan[d.Name]; !have || !d.fits(l.Version) {
				return n + " " + plan[n].Version.String(), d, false
			}
		}
	}
	return "", Dependency{}, true
}

// fetchBest gets the highest version that fits everything planned so far.
func (m *Manager) fetchBest(ctx context.Context, x *Index, name string, plan map[string]layer, order []string) (layer, error) {
	p := x.Package(name)
	if p == nil {
		return layer{}, fmt.Errorf("%s is needed, but isn't available", name)
	}
	var needs []string
	fits := func(v Version) bool {
		needs = needs[:0]
		all := true
		for _, n := range order {
			for _, d := range plan[n].DependsOn {
				if d.Name == name {
					needs = append(needs, fmt.Sprintf("%s needs %s", n, d))
					all = all && d.fits(v)
				}
			}
		}
		return all
	}
	for _, v := range p.Versions {
		if fits(v.Version) {
			return m.fetchLayer(ctx, x, name, &v.Version)
		}
	}
	return layer{}, fmt.Errorf("no version of %s fits: %s", name, strings.Join(needs, ", "))
}
