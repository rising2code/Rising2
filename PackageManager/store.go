package r2pkg

import (
	"context"
	"crypto/sha3"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const indexPath = "Packages.yaml"

func manifestPath(name string, v Version) string {
	return "pkgs/" + name + "/" + v.String() + "/manifest.yaml"
}
func zipPath(name string, v Version) string { return "pkgs/" + name + "/" + v.String() + "/files.zip" }

// Store is where packages come from. A missing file is an error matching fs.ErrNotExist.
type Store interface {
	Get(ctx context.Context, path string) (io.ReadCloser, error)
}

// WritableStore can also be published to.
type WritableStore interface {
	Store
	Put(ctx context.Context, path string, r io.ReadSeeker) error
}

// OpenStore picks the store for a location: an https URL, or a local folder (the mock).
func OpenStore(location string) (Store, error) {
	if location == "" {
		return nil, errors.New("no package store is set")
	}
	if !strings.Contains(location, "://") {
		return DirStore(location), nil
	}
	return NewHTTPStore(location)
}

// ---------- Local folder ----------

// DirStore is a folder with the same structure as the bucket.
type DirStore string

func (d DirStore) file(p string) string { return filepath.Join(string(d), filepath.FromSlash(p)) }

func (d DirStore) Get(_ context.Context, p string) (io.ReadCloser, error) { return os.Open(d.file(p)) }

func (d DirStore) Put(_ context.Context, p string, r io.ReadSeeker) error {
	return writeFileAtomic(d.file(p), r)
}

// writeFileAtomic never leaves half a file under the final name.
func writeFileAtomic(name string, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // fails after the rename, as it should
	_, err = io.Copy(f, r)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(f.Name(), name)
	}
	return err
}

// ---------- HTTPS ----------

// HTTPStore reads a public bucket with plain GETs, no keys.
type HTTPStore struct {
	base   string
	client *http.Client
}

// checkSecure allows plain http only to this computer (tests): Packages.yaml isn't
// signed, so HTTPS is what protects it.
func checkSecure(u *url.URL) error {
	ip := net.ParseIP(u.Hostname())
	if u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()) {
		return nil
	}
	return fmt.Errorf("%s://%s: only https is allowed", u.Scheme, u.Host)
}

func NewHTTPStore(base string) (*HTTPStore, error) {
	u, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	if err := checkSecure(u); err != nil {
		return nil, err
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 30 * time.Second
	return &HTTPStore{strings.TrimRight(base, "/"), &http.Client{
		Transport: t,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return checkSecure(r.URL)
		},
	}}, nil
}

func (s *HTTPStore) Get(ctx context.Context, p string) (io.ReadCloser, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	req, err := http.NewRequestWithContext(ctx, "GET", s.base+"/"+p, nil)
	if err != nil {
		cancel(nil)
		return nil, err
	}
	if p == indexPath {
		req.Header.Set("Cache-Control", "no-cache") // the only file that changes
	}
	resp, err := s.client.Do(req)
	if err != nil {
		cancel(nil)
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel(nil)
		if resp.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("%s/%s: %w", s.base, p, fs.ErrNotExist)
		}
		return nil, fmt.Errorf("%s/%s: server answered %s", s.base, p, resp.Status)
	}
	return &stallReader{resp.Body, ctx, cancel}, nil
}

const stallTimeout = time.Minute

// stallReader gives up when nothing arrives for a minute, however big the file is.
type stallReader struct {
	io.ReadCloser
	ctx    context.Context
	cancel context.CancelCauseFunc
}

func (r *stallReader) Read(b []byte) (int, error) {
	t := time.AfterFunc(stallTimeout, func() { r.cancel(errors.New("download stalled")) })
	n, err := r.ReadCloser.Read(b)
	t.Stop()
	if err != nil && err != io.EOF && context.Cause(r.ctx) != nil {
		err = context.Cause(r.ctx)
	}
	return n, err
}

func (r *stallReader) Close() error { r.cancel(nil); return r.ReadCloser.Close() }

// ---------- Helpers ----------

const maxYAML = 64 << 20

func getSmall(ctx context.Context, s Store, p string) ([]byte, error) {
	r, err := s.Get(ctx, p)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, maxYAML+1))
	if err == nil && len(b) > maxYAML {
		err = errors.New("file is far too big")
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return b, nil
}

func getIndex(ctx context.Context, s Store) (*Index, error) {
	b, err := getSmall(ctx, s, indexPath)
	if err != nil {
		return nil, err
	}
	return parseIndex(b)
}

func sha3Hex(b []byte) string {
	h := sha3.Sum384(b)
	return hex.EncodeToString(h[:])
}
