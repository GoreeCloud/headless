// SPDX-License-Identifier: Apache-2.0
package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Publish a complete, synced file without replacing an existing destination.
// Requires a trusted local destination parent on a hard-link capable filesystem.
func publishArtifact(path string, raw []byte) (err error) {
	if len(raw) == 0 || len(raw) > maxOutput {
		return errors.New("invalid artifact length")
	}
	dir := filepath.Dir(path)
	f, e := os.CreateTemp(dir, ".gc-headless-artifact-")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer func() {
		if e := os.Remove(tmp); e != nil {
			err = errors.Join(err, e)
		}
	}()
	n, e := f.Write(raw)
	if e == nil && n != len(raw) {
		e = io.ErrShortWrite
	}
	if e == nil {
		e = f.Sync()
	}
	e = errors.Join(e, f.Close())
	if e != nil {
		return e
	}
	if e = os.Link(tmp, path); e != nil {
		return e
	}
	// The destination is complete even if directory sync fails; report uncertainty.
	return syncDir(dir)
}
