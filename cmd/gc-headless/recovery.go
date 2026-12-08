// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var errWorkerBusy = errors.New("another Headless worker holds the recovery lock")
var unitPattern = regexp.MustCompile(`^gc-headless-fixture-[0-9a-f]{32}\.service$`)
var bootPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type recoveryRecord struct {
	Version int       `json:"version"`
	Unit    string    `json:"unit"`
	BootID  string    `json:"bootId"`
	Created time.Time `json:"created"`
}
type recoveryGuard struct {
	dir  string
	lock *os.File
}

func privateOwner(st os.FileInfo, mode os.FileMode) bool {
	uid, ok := st.Sys().(*syscall.Stat_t)
	return ok && uid.Uid == uint32(os.Geteuid()) && st.Mode() == mode
}
func recoveryDir() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, e := os.UserHomeDir()
		if e != nil {
			return "", e
		}
		base = filepath.Join(home, ".local", "state")
	}
	if !filepath.IsAbs(base) {
		return "", errors.New("state home must be absolute")
	}
	return filepath.Join(base, "gc-headless-recovery"), nil
}
func privateFile(path string, flags int) (*os.File, error) {
	fd, e := syscall.Open(path, flags|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0600)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), path)
	st, e := f.Stat()
	if e != nil || !privateOwner(st, 0600) || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		f.Close()
		return nil, errors.New("unsafe recovery file")
	}
	return f, nil
}
func openRecovery() (g *recoveryGuard, err error) {
	dir, e := recoveryDir()
	if e != nil {
		return nil, e
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	real, e := filepath.EvalSymlinks(dir)
	if e != nil || real != dir {
		return nil, errors.New("recovery directory must not be symlinked")
	}
	st, e := os.Lstat(dir)
	if e != nil || !privateOwner(st, os.ModeDir|0700) {
		return nil, errors.New("unsafe recovery directory")
	}
	// Persist the directory chain before a worker can create a journal.
	// Qualified local filesystem and trusted parent paths are required.
	for d := dir; ; d = filepath.Dir(d) {
		if e = syncDir(d); e != nil {
			return nil, errors.New("recovery directory durability unconfirmed")
		}
		if d == "/" {
			break
		}
	}
	f, e := privateFile(filepath.Join(dir, "lock"), syscall.O_RDWR|syscall.O_CREAT)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		if errors.Is(e, syscall.EWOULDBLOCK) {
			return nil, errWorkerBusy
		}
		return nil, e
	}
	return &recoveryGuard{dir: dir, lock: f}, nil
}
func (g *recoveryGuard) close()      { _ = g.lock.Close() }
func (g *recoveryGuard) sync() error { return syncDir(g.dir) }
func syncDir(dir string) error {
	f, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func (g *recoveryGuard) read() (*recoveryRecord, error) {
	f, e := privateFile(filepath.Join(g.dir, "pending.json"), syscall.O_RDONLY)
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || len(data) > 4096 {
		return nil, errors.New("invalid recovery record")
	}
	var r recoveryRecord
	if e = json.Unmarshal(data, &r); e != nil || r.Version != 1 || !unitPattern.MatchString(r.Unit) || !bootPattern.MatchString(r.BootID) || r.Created.IsZero() {
		return nil, errors.New("invalid recovery record")
	}
	return &r, nil
}
func (g *recoveryGuard) check() error {
	r, e := g.read()
	if e != nil {
		return fmt.Errorf("%w: recovery record invalid", errIsolationCleanup)
	}
	if r != nil {
		return fmt.Errorf("%w: pending isolated worker; inspect recovery status", errIsolationCleanup)
	}
	return nil
}
func bootID() (string, error) {
	b, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if e != nil {
		return "", e
	}
	s := strings.TrimSpace(string(b))
	if !bootPattern.MatchString(s) {
		return "", errors.New("invalid boot identity")
	}
	return s, nil
}
func (g *recoveryGuard) begin(unit string) error {
	if !unitPattern.MatchString(unit) {
		return errors.New("invalid owned unit")
	}
	boot, e := bootID()
	if e != nil {
		return e
	}
	f, e := privateFile(filepath.Join(g.dir, "pending.json"), syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL)
	if e != nil {
		return fmt.Errorf("%w: cannot create recovery record", errIsolationCleanup)
	}
	r := recoveryRecord{Version: 1, Unit: unit, BootID: boot, Created: time.Now().UTC()}
	e = json.NewEncoder(f).Encode(r)
	if e == nil {
		e = f.Sync()
	}
	e = errors.Join(e, f.Close())
	if e == nil {
		e = g.sync()
	}
	if e != nil {
		return fmt.Errorf("%w: recovery record write not confirmed", errIsolationCleanup)
	}
	return nil
}
func (g *recoveryGuard) clear() error {
	if e := os.Remove(filepath.Join(g.dir, "pending.json")); e != nil {
		return fmt.Errorf("%w: cannot clear recovery record", errIsolationCleanup)
	}
	if e := g.sync(); e != nil {
		return fmt.Errorf("%w: recovery record removal not durable", errIsolationCleanup)
	}
	return nil
}
func recoveryPreflight() error {
	g, e := openRecovery()
	if e != nil {
		return e
	}
	defer g.close()
	return g.check()
}
func priorBoot(r *recoveryRecord, current string) bool {
	return r != nil && bootPattern.MatchString(current) && r.BootID != current
}
func recoveryRun(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 1 || (args[0] != "status" && args[0] != "acknowledge-reboot") {
		return errors.New("usage: gc-headless recovery status|acknowledge-reboot")
	}
	g, e := openRecovery()
	if e != nil {
		return e
	}
	defer g.close()
	r, e := g.read()
	if e != nil {
		return fmt.Errorf("%w: invalid journal; retain for investigation", errIsolationCleanup)
	}
	enc := json.NewEncoder(out)
	if r == nil {
		return enc.Encode(map[string]string{"status": "clear"})
	}
	boot, e := bootID()
	if e != nil {
		return e
	}
	if args[0] == "status" {
		return enc.Encode(map[string]any{"status": "blocked", "unit": r.Unit, "created": r.Created, "previousBoot": priorBoot(r, boot), "recovery": "explicit acknowledgement after a verified reboot"})
	}
	if !priorBoot(r, boot) {
		return errors.New("same boot: recovery record retained; investigate owned unit and reboot before acknowledgement")
	}
	// Never stop or delete any worker, scratch directory, or unrelated resource here.
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b, e := exec.CommandContext(c, "/usr/bin/systemctl", "--user", "show", r.Unit, "--property=LoadState", "--property=ActiveState", "--value").Output()
	if e != nil || !(string(b) == "not-found\ninactive\n" || string(b) == "inactive\nnot-found\n") {
		return errors.New("owned unit absence not confirmed; recovery record retained")
	}
	if e = g.clear(); e != nil {
		return e
	}
	return enc.Encode(map[string]string{"status": "acknowledged", "scope": "prior-boot-record-only"})
}
