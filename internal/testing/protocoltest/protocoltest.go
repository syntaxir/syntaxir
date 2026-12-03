// Package protocoltest serves the tests that record a protocol surface in a golden file: the library
// interface of pkg/runtime/libgo (TestProtocol) and the node representation of
// pkg/runtime/value/impl (TestRepresentation). Each golden begins with the line "protocol N" and
// records the surface of version N.
//
// A version that a base revision (origin/main by default) records is served: parsers generated
// from that revision build against it, so its surface is fixed. A version above it is not served
// yet, and the branch that introduced it can record its surface again as it changes. Check decides
// which case a recording is in, from the golden that the base records (Served).
package protocoltest

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Golden is a recorded surface and the protocol version it is recorded for. The zero value is no
// recording.
type Golden struct {
	Version int
	Surface string
}

// Parse reads the content of a golden file: the line "protocol N", then the surface. Empty data is
// no recording.
func Parse(data string) (Golden, error) {
	if data == "" {
		return Golden{}, nil
	}
	first, rest, _ := strings.Cut(data, "\n")
	v, err := strconv.Atoi(strings.TrimPrefix(first, "protocol "))
	if err != nil || !strings.HasPrefix(first, "protocol ") {
		return Golden{}, fmt.Errorf("the first line must be \"protocol N\": %q", first)
	}
	return Golden{Version: v, Surface: rest}, nil
}

// Served returns the golden that the revision rev records at file, a path relative to the current
// directory in a git checkout, or no recording when rev does not have the file. It reads the
// repository and needs no network: rev is resolved locally, so a remote-tracking revision is as
// recent as the last fetch. It fails when git or rev is not available, so that a recording is not
// checked against a base it could not read.
func Served(rev, file string) (Golden, error) {
	git := func(args ...string) (string, error) {
		var out, stderr bytes.Buffer
		cmd := exec.Command("git", args...)
		cmd.Stdout, cmd.Stderr = &out, &stderr
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
		}
		return out.String(), nil
	}
	if _, err := git("rev-parse", "--verify", "--quiet", rev+"^{commit}"); err != nil {
		return Golden{}, fmt.Errorf("the base revision %s is not available: %w", rev, err)
	}
	prefix, err := git("rev-parse", "--show-prefix")
	if err != nil {
		return Golden{}, err
	}
	object := rev + ":" + filepath.ToSlash(filepath.Join(strings.TrimSpace(prefix), file))
	if _, err := git("cat-file", "-e", object); err != nil {
		return Golden{}, nil
	}
	data, err := git("show", object)
	if err != nil {
		return Golden{}, err
	}
	g, err := Parse(data)
	if err != nil {
		return Golden{}, fmt.Errorf("%s: %w", object, err)
	}
	return g, nil
}

// Check reports whether the surface cur may be recorded when the base revision base serves the
// golden served: when cur is of a version above the served one, which no parser of the base uses,
// or when it records the same surface as the base does. It refuses a changed surface under a
// served version, and a version below the served one (a branch behind its base), with an error
// that ends with bump, the caller's instruction for moving to a new version.
func Check(cur, served Golden, base, bump string) error {
	switch {
	case cur.Version > served.Version:
		return nil
	case cur.Version < served.Version:
		return fmt.Errorf("protocol %d is below protocol %d, which %s serves: rebase onto %s first", cur.Version, served.Version, base, base)
	case cur.Surface == served.Surface:
		return nil
	}
	return fmt.Errorf("%s serves protocol %d with another surface, so it cannot be recorded again: %s", base, cur.Version, bump)
}
