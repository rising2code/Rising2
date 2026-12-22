package s3store

import (
	"context"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	r2pkg "rising2packagemanager"
)

// Runs against a real S3 server, see docker-compose.test.yml.
func TestPublishToS3(t *testing.T) {
	c, err := ConfigFromEnv()
	if err != nil {
		t.Skip("no S3 server configured, run docker-compose.test.yml")
	}
	ctx := context.Background()
	c.Prefix = "test/" + time.Now().Format("20060102-150405.000")
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ { // the server may still be starting; an existing bucket is fine
		resp, err := (&Store{Config{Region: c.Region, Bucket: c.Bucket, AccessKey: c.AccessKey, SecretKey: c.SecretKey}, s.base}).do(ctx, "PUT", "", nil)
		if err == nil {
			resp.Body.Close()
			break
		}
		if strings.Contains(err.Error(), "BucketAlready") {
			break
		}
		if i == 50 {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
	}

	bin := make([]byte, 7_000_000)
	rand.New(rand.NewSource(1)).Read(bin)
	want := map[string]string{"bin/a.tcl": "crlf\r\nlf\n\x00\x1A", "data/b.dds": string(bin)}
	src, local := t.TempDir(), r2pkg.DirStore(t.TempDir())
	for p, b := range want {
		f := filepath.Join(src, p)
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	v := r2pkg.Version{1, 0, 0}
	if _, err := r2pkg.Pack(local, src, "P", v); err != nil {
		t.Fatal(err)
	}
	if err := r2pkg.Publish(ctx, local, s, "P", v); err != nil {
		t.Fatal(err)
	}
	if err := r2pkg.Publish(ctx, local, s, "P", v); err == nil || !strings.Contains(err.Error(), "can't be replaced") {
		t.Fatalf("second publish: %v", err)
	}
	m := &r2pkg.Manager{Base: t.TempDir(), Store: s}
	if err := m.Download(ctx, "P", nil, r2pkg.Ask); err != nil {
		t.Fatal(err)
	}
	for p, b := range want {
		if got, err := os.ReadFile(filepath.Join(m.Root(), p)); err != nil || string(got) != b {
			t.Errorf("%s came back different (%d bytes, %v)", p, len(got), err)
		}
	}

	bad := c
	bad.SecretKey += "x"
	wrong, _ := New(bad)
	if err := wrong.Put(ctx, "x", strings.NewReader("x")); err == nil {
		t.Error("the server accepted a wrong key, so this test proves nothing about signing")
	}
	resp, err := http.Get(s.base.String() + "/" + c.Bucket + "/" + c.Prefix + "/Packages.yaml")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	t.Logf("anonymous read of a private bucket: %s", resp.Status)
}
