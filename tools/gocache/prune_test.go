package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func markerTime() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) }

func hexID(c string) string { return strings.Repeat(c, 64) }

// cacheDir writes entries into a temporary cache directory.
type cacheDir struct {
	t   *testing.T
	dir string
}

// action writes `<id>-a` pointing at the output id, with the modification time mtime.
func (c cacheDir) action(id, output string, mtime time.Time) string {
	content := fmt.Sprintf("v1 %s %s %20d %d\n", id, output, 3, mtime.UnixNano())
	return c.file(id[:2]+"/"+id+"-a", content, mtime)
}

func (c cacheDir) file(rel, content string, mtime time.Time) string {
	c.t.Helper()
	p := filepath.Join(c.dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		c.t.Fatal(err)
	}
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		c.t.Fatal(err)
	}
	return p
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func TestPrune(t *testing.T) {
	old := markerTime().Add(-time.Minute)
	fresh := markerTime().Add(time.Minute)

	tests := []struct {
		name  string
		setup func(c cacheDir) (kept, removed []string)
	}{
		{
			name: "used and unused entries",
			setup: func(c cacheDir) ([]string, []string) {
				usedA := c.action(hexID("a"), hexID("1"), fresh)
				usedD := c.file("11/"+hexID("1")+"-d", "out", old)
				unusedA := c.action(hexID("b"), hexID("2"), old)
				unusedD := c.file("22/"+hexID("2")+"-d", "out", old)
				return []string{usedA, usedD}, []string{unusedA, unusedD}
			},
		},
		{
			name: "executable output directory of a used entry",
			setup: func(c cacheDir) ([]string, []string) {
				a := c.action(hexID("a"), hexID("1"), fresh)
				exe := c.file("11/"+hexID("1")+"-d/lint", "binary", old)
				unusedA := c.action(hexID("b"), hexID("2"), old)
				unusedExe := c.file("22/"+hexID("2")+"-d/sqlc", "binary", old)
				return []string{a, exe}, []string{unusedA, unusedExe}
			},
		},
		{
			name: "the same output saved again keeps its old output",
			setup: func(c cacheDir) ([]string, []string) {
				// A new action entry names an output whose file was not rewritten.
				a := c.action(hexID("a"), hexID("1"), fresh)
				d := c.file("11/"+hexID("1")+"-d", "same", old)
				return []string{a, d}, nil
			},
		},
		{
			name: "an output shared with an unused entry stays",
			setup: func(c cacheDir) ([]string, []string) {
				usedA := c.action(hexID("a"), hexID("1"), fresh)
				d := c.file("11/"+hexID("1")+"-d", "shared", old)
				unusedA := c.action(hexID("b"), hexID("1"), old)
				return []string{usedA, d}, []string{unusedA}
			},
		},
		{
			name: "files that are not entries stay",
			setup: func(c cacheDir) ([]string, []string) {
				trim := c.file("trim.txt", "123", old)
				readme := c.file("README", "x", old)
				expire := c.file("testexpire.txt", "x", old)
				return []string{trim, readme, expire}, nil
			},
		},
		{
			name: "a malformed action entry",
			setup: func(c cacheDir) ([]string, []string) {
				// Newer than the marker: kept, it names no output. Older: deleted.
				freshBad := c.file("aa/"+hexID("a")+"-a", "garbage", fresh)
				oldBad := c.file("bb/"+hexID("b")+"-a", "garbage", old)
				orphan := c.file("11/"+hexID("1")+"-d", "x", old)
				return []string{freshBad}, []string{oldBad, orphan}
			},
		},
		{
			name:  "an empty cache",
			setup: func(c cacheDir) ([]string, []string) { return nil, nil },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			kept, removed := tt.setup(cacheDir{t: t, dir: dir})
			var out bytes.Buffer
			if _, err := prune(dir, pruneOptions{marker: markerTime(), minKeptPercent: 0, dryRun: false}, &out); err != nil {
				t.Fatal(err)
			}
			for _, p := range kept {
				if !exists(p) {
					t.Errorf("%s was deleted", p)
				}
			}
			for _, p := range removed {
				if exists(p) {
					t.Errorf("%s was kept", p)
				}
			}
		})
	}
}

func TestPruneMissingDir(t *testing.T) {
	if _, err := prune(filepath.Join(t.TempDir(), "none"), pruneOptions{marker: markerTime()}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
}

func TestPruneDryRun(t *testing.T) {
	dir := t.TempDir()
	c := cacheDir{t: t, dir: dir}
	a := c.action(hexID("b"), hexID("2"), markerTime().Add(-time.Minute))
	d := c.file("22/"+hexID("2")+"-d", "out", markerTime().Add(-time.Minute))
	var out bytes.Buffer
	res, err := prune(dir, pruneOptions{marker: markerTime(), minKeptPercent: 0, dryRun: true}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(a) || !exists(d) {
		t.Fatal("dry run deleted a file")
	}
	if res.removedActions != 1 || res.removedOutputs != 1 {
		t.Errorf("counts = %+v", res)
	}
	if !strings.Contains(out.String(), a) || !strings.Contains(out.String(), d) {
		t.Errorf("output does not list the files:\n%s", out.String())
	}
}

func TestRunUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"prune"}, {"prune", t.TempDir()}, {"other"}} {
		if err := run(args, &bytes.Buffer{}); err == nil {
			t.Errorf("run(%v) succeeded", args)
		}
	}
}

func TestPruneMinKeptPercent(t *testing.T) {
	old := markerTime().Add(-time.Minute)
	fresh := markerTime().Add(time.Minute)

	// Three of four action entries are used: 75 percent.
	setup := func(t *testing.T) (string, []string) {
		dir := t.TempDir()
		c := cacheDir{t: t, dir: dir}
		var paths []string
		for i, ch := range []string{"a", "b", "c"} {
			paths = append(paths, c.action(hexID(ch), hexID(fmt.Sprint(i+1)), fresh))
		}
		unused := c.action(hexID("d"), hexID("4"), old)
		out := c.file("44/"+hexID("4")+"-d", "out", old)
		return dir, append(paths, unused, out)
	}

	tests := []struct {
		name        string
		percent     int
		wantSkipped bool
	}{
		{"kept ratio below the minimum", 80, true},
		{"kept ratio equal to the minimum", 75, false},
		{"kept ratio above the minimum", 50, false},
		{"minimum zero always prunes", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, paths := setup(t)
			res, err := prune(dir, pruneOptions{marker: markerTime(), minKeptPercent: tt.percent, dryRun: false}, &bytes.Buffer{})
			if err != nil {
				t.Fatal(err)
			}
			if res.skipped != tt.wantSkipped {
				t.Errorf("skipped = %v, want %v", res.skipped, tt.wantSkipped)
			}
			unusedA, unusedD := paths[3], paths[4]
			if got := exists(unusedA) || exists(unusedD); got != tt.wantSkipped {
				t.Errorf("unused entries exist = %v, want %v", got, tt.wantSkipped)
			}
			for _, p := range paths[:3] {
				if !exists(p) {
					t.Errorf("%s was deleted", p)
				}
			}
		})
	}

	t.Run("a cache without action entries", func(t *testing.T) {
		dir := t.TempDir()
		d := cacheDir{t: t, dir: dir}.file("11/"+hexID("1")+"-d", "x", old)
		res, err := prune(dir, pruneOptions{marker: markerTime(), minKeptPercent: 50, dryRun: false}, &bytes.Buffer{})
		if err != nil {
			t.Fatal(err)
		}
		if !res.skipped || !exists(d) {
			t.Errorf("skipped = %v, output exists = %v", res.skipped, exists(d))
		}
	})
}

func TestRunSummary(t *testing.T) {
	dir := t.TempDir()
	c := cacheDir{t: t, dir: dir}
	c.action(hexID("a"), hexID("1"), markerTime().Add(-time.Minute))
	marker := c.file("../marker", "", markerTime())
	var out bytes.Buffer
	if err := run([]string{"prune", dir, "--marker", marker, "--min-kept-percent", "50"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "deleted nothing") {
		t.Errorf("summary = %q", out.String())
	}
}
