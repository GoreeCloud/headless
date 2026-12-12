// SPDX-License-Identifier: Apache-2.0
package destination

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Deliberately opt-in: the hosted unit suite does not qualify host systemd.
// Only test-owned loopback TLS and one-way pipe payloads; no live fetch API.
func TestPipeHandoffQualification(t *testing.T) {
	if os.Getenv("GC_HEADLESS_PIPE_QUALIFY") != "1" {
		t.Skip("requires explicitly qualified local systemd user manager")
	}
	parent, e := os.Readlink("/proc/self/ns/net")
	if e != nil {
		t.Fatal(e)
	}
	helper, e := filepath.Abs("../../workers/verify-pipe-handoff.py")
	if e != nil {
		t.Fatal(e)
	}
	const synthetic = "Synthetic broker text — never a browser instruction.\n<script>literal</script>"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/report" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected request")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, synthetic)
	}))
	defer srv.Close()
	cert := srv.Certificate()
	if len(cert.DNSNames) == 0 {
		t.Fatal("missing test certificate identity")
	}
	host := cert.DNSNames[0]
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	pin := srv.Listener.Addr().(*net.TCPAddr).AddrPort()
	pin = netip.AddrPortFrom(pin.Addr().Unmap(), pin.Port())
	if _, ok := publicIPv4(pin.Addr().String()); ok {
		t.Fatal("test address allowed by production policy")
	}
	tr := newPinnedTransport(host, pin, roots)
	defer tr.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	req, e := http.NewRequestWithContext(ctx, "GET", "https://"+host+"/report", nil)
	if e != nil {
		cancel()
		t.Fatal(e)
	}
	resp, e := tr.RoundTrip(req)
	if e != nil {
		cancel()
		t.Fatal(e)
	}
	raw, e := readPlainResponse(resp)
	cancel()
	if e != nil || string(raw) != synthetic {
		t.Fatal("TLS fixture receipt failed")
	}
	run := func(payload []byte) ([]byte, error) {
		var nonce [16]byte
		if _, e := rand.Read(nonce[:]); e != nil {
			t.Fatal(e)
		}
		unit := "gc-headless-pipe-" + hex.EncodeToString(nonce[:]) + ".service"
		defer func() {
			cleanup, done := context.WithTimeout(context.Background(), 5*time.Second)
			defer done()
			exec.CommandContext(cleanup, "/usr/bin/systemctl", "--user", "stop", unit).Run()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/usr/bin/systemd-run", "--user", "--wait", "--pipe", "--collect", "--quiet", "--unit="+unit,
			"--property=PrivateNetwork=yes", "--property=NoNewPrivileges=yes", "--property=RuntimeMaxSec=10s",
			"--property=MemoryMax=128M", "--property=TasksMax=16", "--property=KillMode=control-group",
			"--property=SystemCallFilter=~@network-io io_uring_setup io_uring_enter io_uring_register", "--property=SystemCallErrorNumber=EPERM",
			"/usr/bin/env", "-i", "PATH=/usr/bin:/bin", "LANG=C.UTF-8", "/usr/bin/python3", "-I", "-B", helper, parent)
		cmd.Stdin = bytes.NewReader(payload)
		return cmd.Output()
	}
	// The trusted helper emits one exact compact receipt. Byte comparison
	// also refuses duplicate keys, case aliases, missing fields or extra data.
	verify := func(payload []byte) {
		t.Helper()
		output, e := run(payload)
		if e != nil {
			t.Fatal("isolated pipe worker failed", e)
		}
		digest := sha256.Sum256(payload)
		expected := fmt.Sprintf("{\"scope\":\"synthetic-pipe-handoff\",\"bytes\":%d,\"sha256\":\"%x\",\"socket_creation_denied\":true,\"uring_setup_refused\":true,\"production_egress_qualified\":false,\"network_enabled\":false}\n", len(payload), digest)
		if !bytes.Equal(output, []byte(expected)) {
			t.Fatal("receipt mismatch")
		}
	}
	verify(raw)
	for _, bad := range [][]byte{bytes.Repeat([]byte("x"), maxResponseBytes+1), {0xff}} {
		output, e := run(bad)
		status, ok := e.(*exec.ExitError)
		if !ok || status.ExitCode() != 2 || len(output) != 0 {
			t.Fatal("invalid input refusal unconfirmed")
		}
	}
	verify(bytes.Repeat([]byte("x"), maxResponseBytes))
	t.Log("Actual loopback TLS text handoff, isolated socket and socketpair denial, io_uring setup refused, exact digest, oversized and invalid UTF-8 rejected; production networking disabled")
}
