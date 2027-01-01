package main

import (
	"maps"
	"slices"
	"sort"
	"strings"
)

// stagedIndex is the index of a staged run.
type stagedIndex struct {
	// objects names the object of each file that ":./<path>" resolves to: stage 0, no gitlink.
	objects map[string]string
	// regular holds the paths of the regular files, of every stage.
	regular []string
	// contents is the content by path, nil before the first read.
	contents map[string]string
}

func (s *scope) stagedIndex() (*stagedIndex, error) {
	if s.index != nil {
		return s.index, nil
	}
	out, err := git(s.root, "ls-files", "--stage", "-z")
	if err != nil {
		return nil, err
	}
	index := &stagedIndex{objects: map[string]string{}}
	for entry := range strings.SplitSeq(out, "\x00") {
		// An entry is "<mode> <object> <stage>\t<path>".
		meta, path, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 {
			continue
		}
		mode, object, stage := fields[0], fields[1], fields[2]
		if strings.HasPrefix(mode, "100") {
			index.regular = append(index.regular, path)
		}
		if stage == "0" && mode != "160000" {
			index.objects[path] = object
		}
	}
	s.index = index
	return index, nil
}

// readIndex returns the staged content of a file of the index. The first call reads every
// document of the index.
func (s *scope) readIndex(rel string) ([]byte, error) {
	index, err := s.stagedIndex()
	if err != nil {
		return nil, err
	}
	if index.contents == nil {
		documents := s.spec.Documents
		paths := slices.DeleteFunc(slices.Sorted(maps.Keys(index.objects)), func(path string) bool {
			return !strings.HasSuffix(path, documents.Extension) && !strings.HasSuffix(path, documents.TranslationSuffix)
		})
		if err := s.loadIndex(paths); err != nil {
			return nil, err
		}
	}
	if _, ok := index.contents[rel]; !ok {
		if err := s.loadIndex([]string{rel}); err != nil {
			return nil, err
		}
	}
	return []byte(index.contents[rel]), nil
}

func (s *scope) loadIndex(paths []string) error {
	objects := make([]string, len(paths))
	for i, path := range paths {
		objects[i] = s.index.objects[path]
	}
	contents, err := gitObjects(s.root, objects)
	if err != nil {
		return err
	}
	if s.index.contents == nil {
		s.index.contents = map[string]string{}
	}
	for i, path := range paths {
		s.index.contents[path] = contents[i]
	}
	return nil
}

// listIndex returns the regular files of the index matching pattern, "*" and a suffix.
func (s *scope) listIndex(pattern string) ([]string, error) {
	index, err := s.stagedIndex()
	if err != nil {
		return nil, err
	}
	suffix := strings.TrimPrefix(pattern, "*")
	var paths []string
	for _, path := range index.regular {
		if strings.HasSuffix(path, suffix) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths, nil
}
