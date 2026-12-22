package r2pkg

import (
	"cmp"
	"crypto/sha3"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

// FileInfo is what is known about one path under $root.
type FileInfo struct {
	Path   string
	OnDisk *Props // nil = not found
	SHA3   string // of the file on disk

	Owner   string // package that owns it, "" if none
	Version Version
	Want    Props // what the owner has

	DidYouMean string // for a path that is nowhere, the most similar one
}

// Info looks up a file by the name a user typed.
func (m *Manager) Info(file string) (*FileInfo, error) {
	p := strings.ReplaceAll(file, `\`, "/")
	if err := checkPath(p); err != nil {
		return nil, err
	}
	layers, err := m.layers()
	if err != nil {
		return nil, err
	}
	own, err := owners(layers)
	if err != nil {
		return nil, err
	}
	i := &FileInfo{Path: p}
	o, owned := own[key(p)]
	if owned {
		i.Path, i.Owner, i.Version, i.Want = o.file.Path, o.pkg, layers[o.at].Version, o.file.Props.Props
	}
	if i.OnDisk, err = m.diskProps(i.Path, nil); err != nil {
		return nil, err
	}
	if i.OnDisk != nil {
		f, err := os.Open(m.onDisk(i.Path))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		h := sha3.New384()
		if _, err := io.Copy(h, f); err != nil {
			return nil, err
		}
		i.SHA3 = hex.EncodeToString(h.Sum(nil))
	}
	if !owned && i.OnDisk == nil {
		var all []string
		for _, k := range sortedKeys(own) {
			all = append(all, own[k].file.Path)
		}
		if err := m.walk(func(p string, _ int64) { all = append(all, p) }); err != nil {
			return nil, err
		}
		i.DidYouMean = Closest(p, all)
	}
	return i, nil
}

// Closest finds the option a user probably meant, or "".
func Closest(typed string, options []string) string {
	best, score := "", max(2, len(typed)/5)+1
	for _, o := range options {
		a, b := strings.ToLower(typed), strings.ToLower(o)
		d := editDistance(a, b)
		if path.Base(a) == path.Base(b) { // right file, wrong folder
			d = min(d, 1)
		}
		if d < score && d < len(typed) {
			best, score = o, d
		}
	}
	return best
}

// editDistance counts the letters to add, delete or replace to get from a to b.
func editDistance(a, b string) int {
	x, y := []rune(a), []rune(b)
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i := range x {
		diag := row[0]
		row[0] = i + 1
		for j := range y {
			next := diag
			if x[i] != y[j] {
				next = 1 + min(diag, row[j], row[j+1])
			}
			diag, row[j+1] = row[j+1], next
		}
	}
	return row[len(y)]
}

func didYouMean(typed string, options []string) string {
	if c := Closest(typed, options); c != "" {
		return fmt.Sprintf(", did you mean %s?", c)
	}
	return ""
}

func noSuchPackage(x *Index, name string) error {
	var all []string
	for _, p := range x.Packages {
		all = append(all, p.Name)
	}
	return fmt.Errorf("there is no package called %q%s", name, cmp.Or(didYouMean(name, all), " (downloadManifest lists them)"))
}

func notInstalled(layers []layer, name string) error {
	var all []string
	for _, l := range layers {
		all = append(all, l.Name)
	}
	return errors.New(name + " isn't installed" + didYouMean(name, all))
}
