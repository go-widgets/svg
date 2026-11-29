// Copyright (c) 2026 the go-widgets/svg authors. All rights reserved.
// Use of this source code is governed by a BSD-3-Clause license that can be
// found in the LICENSE file at the root of this repository.

package capture

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Size bounds: a capture is a picture of a window, not an allocation attack.
const (
	MinSize = 320
	MaxSize = 4096
)

// ParseSize reads "WIDTHxHEIGHT" within [MinSize, MaxSize].
func ParseSize(s string) (w, h int, err error) {
	ws, hs, _ := strings.Cut(s, "x") // no "x": hs is "" and Atoi refuses it
	w, err = strconv.Atoi(ws)
	if err == nil {
		h, err = strconv.Atoi(hs)
	}
	if err != nil || w < MinSize || w > MaxSize || h < MinSize || h > MaxSize {
		return 0, 0, fmt.Errorf("size %q: want WIDTHxHEIGHT, each %d to %d", truncate(s, 40), MinSize, MaxSize)
	}
	return w, h, nil
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

// absPath is a variable so a test can make the resolution fail.
var absPath = filepath.Abs

// DefaultOutDir is the durable directory captures of app go to: under the user's
// config directory, never inside a repository.
func DefaultOutDir(app string) (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, app, "captures"), nil
}

// InsideGitTree reports whether p, or a directory above it, holds a .git.
func InsideGitTree(p string) (bool, error) {
	abs, err := absPath(p)
	if err != nil {
		return false, err
	}
	// d climbs until Dir(d) is d: the root.
	for d, prev := filepath.Dir(abs), ""; d != prev; d, prev = filepath.Dir(d), d {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return true, nil
		}
	}
	return false, nil
}

// RefuseGitTree is the guard every writer shares: it refuses a path inside a
// git work tree, and a path it cannot place. A caller runs it before an
// expensive render, so the refusal costs nothing.
func RefuseGitTree(out string) error {
	in, err := InsideGitTree(out)
	switch {
	case err != nil:
		return fmt.Errorf("refusing to write a capture: cannot tell whether %s is inside a git work tree: %w", out, err)
	case in:
		return fmt.Errorf("refusing to write a capture inside a git work tree (%s)", out)
	}
	return nil
}

// WriteFile writes data to out, refusing a path inside a git work tree. The
// directory is created when missing.
func WriteFile(out string, data []byte) error {
	if err := RefuseGitTree(out); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, data, 0o644)
}
