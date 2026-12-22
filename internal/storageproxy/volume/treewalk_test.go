package volume_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// walkNames walks p and returns the names of the entries, a directory with a trailing `/`. visit
// is called for each entry, if set.
func walkNames(t *testing.T, tree *volume.Tree, p string, visit func(volume.WalkEntry)) ([]string, error) {
	t.Helper()
	var out []string
	err := tree.Walk(t.Context(), volume.WalkInput{Path: p, Visit: func(e volume.WalkEntry) error {
		name := e.Name
		if e.Dir {
			name += "/"
		}
		out = append(out, name)
		if visit != nil {
			visit(e)
		}
		return nil
	}})
	return out, err
}

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o775); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o664); err != nil {
		t.Fatal(err)
	}
}

func TestWalk(t *testing.T) {
	tree, folder := newTree(t, 0)
	put(t, filepath.Join(folder, "a/d/b/한글.txt"), "x")
	put(t, filepath.Join(folder, "a/d/c"), "y")
	if err := os.Mkdir(filepath.Join(folder, "a/d/empty"), 0o775); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("c", filepath.Join(folder, "a/d/link")); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(filepath.Join(folder, "a/d/fifo"), 0o664); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string][]string{
		"a/d":    {"d/", "d/b/", "d/b/한글.txt", "d/c", "d/empty/"},
		"a/d/c":  {"c"},
		".":      {"a/", "a/d/", "a/d/b/", "a/d/b/한글.txt", "a/d/c", "a/d/empty/"},
		"a/none": nil,
	} {
		got, err := walkNames(t, tree, p, nil)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %q %v, want %q", p, got, err, want)
		}
	}
}

func TestWalkDeeperThanTheOpenDirectoriesAndWiderThanABatch(t *testing.T) {
	const maxOpen = 3
	tree, folder := newTree(t, maxOpen)
	deep(t, folder, 40)
	const wide = 2500
	for i := range wide {
		put(t, filepath.Join(folder, "top/d/wide", fmt.Sprintf("%05d", i)), "")
	}
	deepest, most := 0, 0
	tree.OnStep(func(depth, open int) { deepest, most = max(deepest, depth), max(most, open) })
	got, err := walkNames(t, tree, "top", nil)
	if err != nil {
		t.Fatal(err)
	}
	unique := slices.Compact(slices.Sorted(slices.Values(got)))
	// Each level has its directory, f and side; the wide directory is one more level.
	if want := 40*3 + wide + 1; len(got) != want || len(unique) != want {
		t.Errorf("%d entries, %d unique, want %d", len(got), len(unique), want)
	}
	if deepest < 40 || most > maxOpen {
		t.Errorf("depth %d with %d directories open", deepest, most)
	}
}

// A read of a directory may give a name that was made again twice; the walk takes it once. The read
// cannot be made to do that, so the step that orders the names is checked.
func TestWalkTakesARepeatedNameOnce(t *testing.T) {
	got := volume.SortedNames([]string{"b", "a", "b", "c", "a", "b"})
	if want := []string{"a", "b", "c"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// Every name is read once, also of a wide directory whose entries are left out and of a parent
// that is closed and opened again.
func TestWalkReadsEachNameOnce(t *testing.T) {
	tree, folder := newTree(t, 1)
	const links = 3000
	for i := range 3 {
		put(t, filepath.Join(folder, "d", fmt.Sprintf("sub%d", i), "deeper", "f"), "")
	}
	for i := range links {
		if err := os.Symlink("sub0", filepath.Join(folder, "d", fmt.Sprintf("%05d", i))); err != nil {
			t.Fatal(err)
		}
	}
	read, visited := 0, 0
	err := tree.Walk(t.Context(), volume.WalkInput{
		Path:  "d",
		Read:  func(names int) error { read += names; return nil },
		Visit: func(volume.WalkEntry) error { visited++; return nil },
	})
	// d holds the links and three directories, each with deeper and its file.
	if want := links + 3*3; err != nil || read != want || visited != 1+3*3 {
		t.Errorf("read %d names, want %d, and visited %d: %v", read, want, visited, err)
	}
	stopped := tree.Walk(t.Context(), volume.WalkInput{Path: "d", Read: func(int) error { return io.ErrShortBuffer }, Visit: func(volume.WalkEntry) error { return nil }})
	if stopped != io.ErrShortBuffer {
		t.Errorf("the error of the read: %v", stopped)
	}
}

func TestWalkLeavesOutWhatIsGone(t *testing.T) {
	tree, folder := newTree(t, 1)
	put(t, filepath.Join(folder, "d/a"), "x")
	put(t, filepath.Join(folder, "d/b"), "x")
	put(t, filepath.Join(folder, "d/c/f"), "x")
	put(t, filepath.Join(folder, "d/e"), "x")
	got, err := walkNames(t, tree, "d", func(e volume.WalkEntry) {
		if e.Name != "d/a" {
			return
		}
		for _, p := range []string{"d/b", "d/c"} {
			if err := os.RemoveAll(filepath.Join(folder, p)); err != nil {
				t.Fatal(err)
			}
		}
	})
	if want := []string{"d/", "d/a", "d/e"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("%q %v, want %q", got, err, want)
	}
}

// The closed parents of the walk are opened again from the vfolder: one that was replaced fails the
// walk, and one that was removed is left out.
func TestWalkOfAChangedParent(t *testing.T) {
	for _, replaced := range []bool{true, false} {
		tree, folder := newTree(t, 1)
		put(t, filepath.Join(folder, "d/a/f"), "x")
		put(t, filepath.Join(folder, "d/z"), "x")
		got, err := walkNames(t, tree, "d", func(e volume.WalkEntry) {
			if e.Name != "d/a/f" {
				return
			}
			if err := os.Rename(filepath.Join(folder, "d"), filepath.Join(folder, "old")); err != nil {
				t.Fatal(err)
			}
			if replaced {
				put(t, filepath.Join(folder, "d/z"), "other")
			}
		})
		if (err != nil) != replaced {
			t.Errorf("replaced %v: %q %v", replaced, got, err)
		}
		if slices.Contains(got, "d/z") {
			t.Errorf("replaced %v: the walk went on elsewhere: %q", replaced, got)
		}
	}
}

func TestWalkStops(t *testing.T) {
	tree, folder := newTree(t, 0)
	put(t, filepath.Join(folder, "d/a"), "x")
	put(t, filepath.Join(folder, "d/b"), "x")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	visited, steps := 0, 0
	err := tree.Walk(ctx, volume.WalkInput{Path: "d", Step: func() { steps++ }, Visit: func(e volume.WalkEntry) error {
		visited++
		if e.File != nil {
			defer cancel()
		}
		return nil
	}})
	if err == nil || visited != 2 || steps != 3 {
		t.Errorf("%d entries, %d steps: %v", visited, steps, err)
	}
	failed := tree.Walk(t.Context(), volume.WalkInput{Path: "d", Visit: func(volume.WalkEntry) error { return io.ErrClosedPipe }})
	if failed != io.ErrClosedPipe {
		t.Errorf("the error of the visit: %v", failed)
	}
}

func TestCheckSelection(t *testing.T) {
	tree, folder := newTree(t, 0)
	special(t, folder)
	for _, p := range []string{".", "d", "d/f"} {
		if err := tree.CheckSelection(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, p := range []string{"d/none", "fifo", "out", "in", "dl", "sock"} {
		if err := tree.CheckSelection(p); err == nil {
			t.Errorf("%s: no error", p)
		}
	}
}
