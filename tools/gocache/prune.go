package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// entryKind returns 'a' or 'd' for the name of a cache entry, `<64 hex digits>-a` or `-d`
// (cmd/go/internal/cache), and 0 for any other name.
func entryKind(name string) byte {
	const idLen = 64
	if len(name) != idLen+2 || name[idLen] != '-' || (name[idLen+1] != 'a' && name[idLen+1] != 'd') {
		return 0
	}
	for _, c := range []byte(name[:idLen]) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return 0
		}
	}
	return name[idLen+1]
}

// pruneOptions are the settings of one prune.
type pruneOptions struct {
	marker         time.Time
	minKeptPercent int
	dryRun         bool
}

type pruneResult struct {
	skipped        bool
	total          int
	kept           int
	removedActions int
	removedOutputs int
	removedBytes   int64
}

// prune deletes the action entries not newer than marker and the outputs no kept entry names.
// When the kept entries are less than minKeptPercent of all of them, it deletes nothing.
func prune(dir string, opt pruneOptions, out io.Writer) (pruneResult, error) {
	var res pruneResult
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return res, nil
	}

	type entry struct {
		path string
		size int64
	}
	var oldActions, outputs []entry
	keep := map[string]bool{}

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		kind := entryKind(d.Name())
		if kind == 0 {
			return nil
		}
		if kind == 'd' {
			// An executable's output is a directory; the entries inside are not entries.
			outputs = append(outputs, entry{path, sizeOf(path)})
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.ModTime().After(opt.marker) {
			oldActions = append(oldActions, entry{path, info.Size()})
			return nil
		}
		res.kept++
		if id, ok := outputID(path); ok {
			keep[id+"-d"] = true
		}
		return nil
	})
	if err != nil {
		return res, err
	}

	res.total = res.kept + len(oldActions)
	if opt.minKeptPercent > 0 && (res.total == 0 || res.kept*100 < opt.minKeptPercent*res.total) {
		res.skipped = true
		return res, nil
	}

	remove := func(e entry) error {
		if opt.dryRun {
			_, err := fmt.Fprintln(out, e.path)
			return err
		}
		return os.RemoveAll(e.path)
	}
	for _, e := range oldActions {
		if err := remove(e); err != nil {
			return res, err
		}
		res.removedActions++
		res.removedBytes += e.size
	}
	for _, e := range outputs {
		if keep[filepath.Base(e.path)] {
			continue
		}
		if err := remove(e); err != nil {
			return res, err
		}
		res.removedOutputs++
		res.removedBytes += e.size
	}
	if !opt.dryRun {
		return res, removeEmptyDirs(dir)
	}
	return res, nil
}

// outputID reads the output id, the third field of `v1 <action id> <output id> <size> <time>`.
func outputID(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	f := strings.Fields(string(b))
	if len(f) != 5 || f[0] != "v1" || len(f[2]) != 64 {
		return "", false
	}
	return f[2], true
}

func sizeOf(path string) int64 {
	var n int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := d.Info(); err == nil && !d.IsDir() {
			n += info.Size()
		}
		return nil
	})
	return n
}

// removeEmptyDirs removes the empty directories under dir, not dir itself.
func removeEmptyDirs(dir string) error {
	var dirs []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != dir {
			dirs = append(dirs, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		// A non-empty directory makes os.Remove fail, which is the intent.
		_ = os.Remove(dirs[i])
	}
	return nil
}
