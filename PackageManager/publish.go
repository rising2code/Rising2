package r2pkg

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"crypto/sha3"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (p *IndexPackage) sortVersions() {
	slices.SortFunc(p.Versions, func(a, b IndexVersion) int { return b.Version.Compare(a.Version) })
}

// Pack zips a folder (same structure as $root) and writes files.zip and manifest.yaml
// into the local store. It only lists files and hashes: dependsOn and the rules are
// written into the manifest by hand, then Publish makes the version available.
func Pack(local DirStore, folder, name string, ver Version) (manifest string, err error) {
	if err := checkName(name); err != nil {
		return "", err
	}
	manifest = local.file(manifestPath(name, ver))
	if _, err := os.Lstat(manifest); err == nil {
		return "", fmt.Errorf("%s already exists. To pack again, delete its folder (it may hold rules written by hand)", manifest)
	}
	var paths []string
	err = filepath.WalkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(folder, p)
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is a link or special file, only plain files can be packed", p)
		}
		rel = filepath.ToSlash(rel)
		paths = append(paths, rel)
		return checkPath(rel)
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", fmt.Errorf("%s has no files", folder)
	}
	slices.Sort(paths)

	zipFile := local.file(zipPath(name, ver))
	if err := os.MkdirAll(filepath.Dir(zipFile), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(zipFile), ".tmp-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	m := &Manifest{Name: name, Version: ver}
	sum := sha3.New384()
	z := zip.NewWriter(io.MultiWriter(tmp, sum))
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(w, flate.BestCompression)
	})
	for _, p := range paths {
		props, err := packFile(z, filepath.Join(folder, filepath.FromSlash(p)), p)
		if err != nil {
			return "", err
		}
		m.Files = append(m.Files, File{FileProps{Props: props}, p})
	}
	if err := z.Close(); err != nil {
		return "", err
	}
	st, err := tmp.Stat()
	if err != nil {
		return "", err
	}
	m.Zip = ZipInfo{st.Size(), hex.EncodeToString(sum.Sum(nil))}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), zipFile); err != nil {
		return "", err
	}
	return manifest, writeFileAtomic(manifest, bytes.NewReader(formatNewManifest(m)))
}

func packFile(z *zip.Writer, src, name string) (Props, error) {
	f, err := os.Open(src)
	if err != nil {
		return Props{}, err
	}
	defer f.Close()
	// A fixed date, so the same folder always gives the same zip.
	w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate,
		Modified: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		return Props{}, err
	}
	return copyProps(w, f)
}

// copyProps copies r to w unchanged and returns the size and CRC of what went through.
func copyProps(w io.Writer, r io.Reader) (Props, error) {
	h := crc32.NewIEEE()
	n, err := io.CopyBuffer(struct{ io.Writer }{io.MultiWriter(w, h)}, r, make([]byte, 256<<10))
	return Props{fmt.Sprintf("%08x", h.Sum32()), n}, err
}

// Publish adds a packed version to the local Packages.yaml. Run it again after editing
// the manifest. If remote isn't nil the same bytes are uploaded there too.
func Publish(ctx context.Context, local DirStore, remote WritableStore, name string, ver Version) error {
	if err := checkName(name); err != nil {
		return err
	}
	raw, err := os.ReadFile(local.file(manifestPath(name, ver)))
	if err != nil {
		return err
	}
	m, err := parseManifest(raw, name, ver, true)
	if err != nil {
		return err
	}
	zf := local.file(zipPath(name, ver))
	if err := checkZip(zf, m); err != nil {
		return err
	}
	localIndex, err := addToIndex(ctx, local, m, raw, true)
	if err != nil {
		return err
	}
	if remote != nil {
		remoteIndex, err := addToIndex(ctx, remote, m, raw, false)
		if err != nil {
			return fmt.Errorf("remote store: %w", err)
		}
		f, err := os.Open(zf)
		if err != nil {
			return err
		}
		defer f.Close()
		// Packages.yaml goes last: until then nobody sees the new version.
		for _, up := range []struct {
			path string
			r    io.ReadSeeker
		}{
			{zipPath(name, ver), f},
			{manifestPath(name, ver), bytes.NewReader(raw)},
			{indexPath, bytes.NewReader(formatIndex(remoteIndex))},
		} {
			if err := remote.Put(ctx, up.path, up.r); err != nil {
				return fmt.Errorf("upload %s: %w", up.path, err)
			}
		}
	}
	return local.Put(ctx, indexPath, bytes.NewReader(formatIndex(localIndex)))
}

// addToIndex returns the store's Packages.yaml with this version added.
func addToIndex(ctx context.Context, s Store, m *Manifest, raw []byte, replace bool) (*Index, error) {
	x, err := getIndex(ctx, s)
	if errors.Is(err, fs.ErrNotExist) {
		x, err = &Index{}, nil
	}
	if err != nil {
		return nil, err
	}
	for _, d := range m.DependsOn {
		p := x.Package(d.Name)
		if p == nil || !slices.ContainsFunc(p.Versions, func(v IndexVersion) bool { return d.fits(v.Version) }) {
			return nil, fmt.Errorf("%s needs %s, which isn't published there yet", m.Name, d)
		}
	}
	p := x.Package(m.Name)
	if p == nil {
		for _, o := range x.Packages {
			if strings.EqualFold(o.Name, m.Name) {
				return nil, fmt.Errorf("the package is already called %s", o.Name)
			}
		}
		x.Packages = append(x.Packages, IndexPackage{Name: m.Name})
		slices.SortFunc(x.Packages, func(a, b IndexPackage) int { return strings.Compare(a.Name, b.Name) })
		p = x.Package(m.Name)
	}
	if v := p.find(m.Version); v == nil {
		p.Versions = append(p.Versions, IndexVersion{m.Version, sha3Hex(raw)})
	} else if replace {
		v.SHA3 = sha3Hex(raw)
	} else {
		return nil, fmt.Errorf("%s %s is already published and can't be replaced, use a new version", m.Name, m.Version)
	}
	p.sortVersions()
	if p.Latest() == m.Version {
		p.Description, p.GuiText = m.Description, m.GuiText
	}
	return x, nil
}

// checkZip makes sure a zip is the one the manifest describes.
func checkZip(file string, m *Manifest) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha3.New384()
	n, err := io.Copy(h, f)
	if err != nil {
		return err
	}
	if n != m.Zip.SizeBytes || hex.EncodeToString(h.Sum(nil)) != m.Zip.SHA3 {
		return fmt.Errorf("files.zip of %s %s doesn't match the sha3 in its manifest", m.Name, m.Version)
	}
	z, err := zip.NewReader(f, n)
	if err != nil {
		return err
	}
	return checkZipList(z, m)
}

// checkZipList: the zip must hold exactly the files in the manifest.
func checkZipList(z *zip.Reader, m *Manifest) error {
	want := make(map[string]Props, len(m.Files))
	for _, f := range m.Files {
		want[f.Path] = f.Props.Props
	}
	for _, e := range z.File {
		p, ok := want[e.Name]
		if !ok || !e.Mode().IsRegular() || p != (Props{fmt.Sprintf("%08x", e.CRC32), int64(e.UncompressedSize64)}) {
			return fmt.Errorf("files.zip of %s %s doesn't match the manifest at %q", m.Name, m.Version, e.Name)
		}
		delete(want, e.Name)
	}
	for p := range want {
		return fmt.Errorf("files.zip of %s %s is missing %q", m.Name, m.Version, p)
	}
	return nil
}
