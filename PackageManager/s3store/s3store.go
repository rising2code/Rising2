// Package s3store uploads packages to an S3 bucket. It needs keys, so only the publisher's
// CLI uses it; the Launcher must not import it.
package s3store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
)

// Config of a bucket on any S3-compatible service.
type Config struct {
	Endpoint  string // https://s3.gra.io.cloud.ovh.net
	Region    string // gra
	Bucket    string
	Prefix    string // folder inside the bucket, may be empty
	AccessKey string
	SecretKey string
	ACL       string // e.g. public-read; empty = the bucket's own policy decides
}

// ConfigFromEnv reads the R2PKG_S3_* variables.
func ConfigFromEnv() (Config, error) {
	var missing []string
	get := func(name string, required bool) string {
		v := os.Getenv("R2PKG_S3_" + name)
		if v == "" && required {
			missing = append(missing, "R2PKG_S3_"+name)
		}
		return v
	}
	c := Config{
		Endpoint: get("ENDPOINT", true), Region: get("REGION", true), Bucket: get("BUCKET", true),
		Prefix: get("PREFIX", false), ACL: get("ACL", false),
		AccessKey: get("ACCESS_KEY", true), SecretKey: get("SECRET_KEY", true),
	}
	if len(missing) > 0 {
		return c, fmt.Errorf("not set: %s", strings.Join(missing, ", "))
	}
	return c, nil
}

type Store struct {
	c    Config
	base *url.URL
}

func New(c Config) (*Store, error) {
	u, err := url.Parse(strings.TrimRight(c.Endpoint, "/"))
	if err != nil {
		return nil, err
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"
	if u.Host == "" || u.Path != "" || u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return nil, fmt.Errorf("S3 endpoint %q must look like https://host", c.Endpoint)
	}
	return &Store{c, u}, nil
}

func (s *Store) Get(ctx context.Context, p string) (io.ReadCloser, error) {
	resp, err := s.do(ctx, "GET", p, nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (s *Store) Put(ctx context.Context, p string, r io.ReadSeeker) error {
	resp, err := s.do(ctx, "PUT", p, r)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// do sends one request signed with AWS Signature V4.
func (s *Store) do(ctx context.Context, method, p string, body io.ReadSeeker) (*http.Response, error) {
	u := *s.base
	u.Path = "/" + path.Join(s.c.Bucket, s.c.Prefix, p)

	h := sha256.New()
	var size int64
	var reader io.Reader
	if body != nil {
		var err error
		if size, err = io.Copy(h, body); err != nil {
			return nil, err
		}
		if _, err = body.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		reader = io.NopCloser(body) // the caller closes it
	}
	payload := hex.EncodeToString(h.Sum(nil))
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return nil, err
	}
	req.ContentLength = size
	now := time.Now().UTC()
	stamp, day := now.Format("20060102T150405Z"), now.Format("20060102")

	// Signed headers, in alphabetical order.
	headers := [][2]string{{"host", u.Host}}
	if s.c.ACL != "" && method == "PUT" {
		headers = append(headers, [2]string{"x-amz-acl", s.c.ACL})
	}
	headers = append(headers, [2]string{"x-amz-content-sha256", payload}, [2]string{"x-amz-date", stamp})
	var canonical, names strings.Builder
	for i, kv := range headers {
		if i > 0 {
			names.WriteString(";")
			req.Header.Set(kv[0], kv[1])
		}
		names.WriteString(kv[0])
		canonical.WriteString(kv[0] + ":" + kv[1] + "\n")
	}
	request := strings.Join([]string{method, u.EscapedPath(), "", canonical.String(), names.String(), payload}, "\n")
	scope := day + "/" + s.c.Region + "/s3/aws4_request"
	hashed := sha256.Sum256([]byte(request))
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(hashed[:])
	sign := []byte("AWS4" + s.c.SecretKey)
	for _, part := range []string{day, s.c.Region, "s3", "aws4_request", toSign} {
		mac := hmac.New(sha256.New, sign)
		mac.Write([]byte(part))
		sign = mac.Sum(nil)
	}
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%x",
		s.c.AccessKey, scope, names.String(), sign))
	if method == "PUT" && path.Base(p) == "Packages.yaml" {
		req.Header.Set("Cache-Control", "no-cache")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 == 2 {
		return resp, nil
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
	if resp.StatusCode == http.StatusNotFound && !strings.Contains(string(msg), "NoSuchBucket") {
		return nil, fmt.Errorf("%s: %w", p, fs.ErrNotExist)
	}
	return nil, errors.New(method + " " + p + ": " + resp.Status + " " + string(msg))
}
