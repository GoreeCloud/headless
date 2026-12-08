// SPDX-License-Identifier: Apache-2.0
package client

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateRuntime(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	sock := filepath.Join(dir, "api.sock")
	l, e := net.Listen("unix", sock)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	if e = os.Chmod(sock, 0600); e != nil {
		t.Fatal(e)
	}
	token := strings.Repeat("a", 64)
	p := filepath.Join(dir, "token")
	if e = os.WriteFile(p, []byte(token), 0600); e != nil {
		t.Fatal(e)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token || r.Host != "localhost" {
			t.Error("invalid client auth")
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v1/health":
			_, _ = w.Write([]byte(`{"status":"ready"}`))
		case "/v1/jobs/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa":
			_, _ = w.Write([]byte(`{"id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","state":"succeeded","format":"png","result":{"bytes":3,"sha256":"bad"}}`))
		case "/v1/jobs/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/artifact":
			_, _ = w.Write([]byte("bad"))
		default:
			http.NotFound(w, r)
		}
	})}
	go srv.Serve(l)
	defer srv.Close()
	c, e := Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	h, e := c.Health(context.Background())
	if e != nil || h["status"] != "ready" {
		t.Fatal(h, e)
	}
	if _, e = c.Job(context.Background(), "../health"); e == nil {
		t.Fatal("invalid ID accepted")
	}
	if _, _, e = c.Artifact(context.Background(), strings.Repeat("a", 32)); e == nil {
		t.Fatal("invalid digest accepted")
	}
	if e = os.Chmod(p, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(dir); e == nil {
		t.Fatal("public token accepted")
	}
	if e = os.Remove(p); e != nil {
		t.Fatal(e)
	}
	target := filepath.Join(dir, "other")
	if e = os.WriteFile(target, []byte(token), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(target, p); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(dir); e == nil {
		t.Fatal("token symlink accepted")
	}
}
