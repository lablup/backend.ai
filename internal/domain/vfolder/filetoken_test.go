package vfolder_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

func ptr(s string) *string { return &s }

func TestFileTokenInputValidate(t *testing.T) {
	g, err := vfolder.FileTokenInput{Operations: []string{"download", "list", "download"}, PathPrefix: ptr("a//b/../c/")}.Validate()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.Operations, []vfolder.FileOperation{vfolder.FileDownload, vfolder.FileList}) || g.PathPrefix != "a/c" {
		t.Errorf("grant = %+v", g)
	}
	if !g.ReadOnly() || !g.Reads() || g.Writes() || g.TTL() != vfolder.FileTokenReadTTL {
		t.Errorf("read grant: ReadOnly=%v Reads=%v Writes=%v TTL=%v", g.ReadOnly(), g.Reads(), g.Writes(), g.TTL())
	}
	root, err := vfolder.FileTokenInput{Operations: []string{"upload"}}.Validate()
	if err != nil || root.PathPrefix != vfolder.RootPath || root.ReadOnly() || root.TTL() != vfolder.FileTokenWriteTTL {
		t.Errorf("upload grant = %+v, %v", root, err)
	}
	del, err := vfolder.FileTokenInput{Operations: []string{"download", "delete"}}.Validate()
	if err != nil || !del.Reads() || !del.Writes() || del.TTL() != vfolder.FileTokenDestructiveTTL {
		t.Errorf("delete grant = %+v, %v", del, err)
	}
}

func TestFileTokenInputRejects(t *testing.T) {
	for name, in := range map[string]vfolder.FileTokenInput{
		"no operation":      {},
		"unknown operation": {Operations: []string{"chmod"}},
		"absolute path":     {Operations: []string{"list"}, PathPrefix: ptr("/etc")},
		"escaping path":     {Operations: []string{"list"}, PathPrefix: ptr("a/../../b")},
		"parent path":       {Operations: []string{"list"}, PathPrefix: ptr("..")},
		"nul":               {Operations: []string{"list"}, PathPrefix: ptr("a\x00b")},
		"control character": {Operations: []string{"list"}, PathPrefix: ptr("a\nb")},
		"too long":          {Operations: []string{"list"}, PathPrefix: ptr(strings.Repeat("a", vfolder.MaxPathPrefixBytes+1))},
	} {
		if _, err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want invalid input", name, err)
		}
	}
}

func TestCheckFileAccessible(t *testing.T) {
	if err := vfolder.CheckFileAccessible(lifecycle.StateReady, lifecycle.NoRequest, "v"); err != nil {
		t.Errorf("ready: %v", err)
	}
	for name, err := range map[string]error{
		"deleted":   vfolder.CheckFileAccessible(lifecycle.StateDeleted, lifecycle.NoRequest, "v"),
		"purging":   vfolder.CheckFileAccessible(lifecycle.StateReady, lifecycle.DesiredPurged, "v"),
		"creating":  vfolder.CheckFileAccessible(vfolder.StateCreating, lifecycle.NoRequest, "v"),
		"no volume": vfolder.CheckFileAccessible(lifecycle.StateReady, lifecycle.NoRequest, ""),
	} {
		if !errors.Is(err, errcode.Conflict) {
			t.Errorf("%s: %v, want a conflict", name, err)
		}
	}
}

func TestStoragePermissionsOfTheOperations(t *testing.T) {
	g, err := vfolder.FileTokenInput{Operations: []string{"list", "upload", "download", "mkdir", "rename", "delete"}}.Validate()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"upload-file", "download-file", "modify-vfolder"}
	if got := g.StoragePermissions(); !slices.Equal(got, want) {
		t.Errorf("permissions = %v, want %v", got, want)
	}
	list, _ := vfolder.FileTokenInput{Operations: []string{"list"}}.Validate()
	if got := list.StoragePermissions(); len(got) != 0 {
		t.Errorf("list needs %v, want none", got)
	}
}

func TestPathPrefixIsNotDecoded(t *testing.T) {
	g, err := vfolder.FileTokenInput{Operations: []string{"list"}, PathPrefix: ptr("a%2F..%2Fb")}.Validate()
	if err != nil || g.PathPrefix != "a%2F..%2Fb" {
		t.Errorf("grant = %+v, %v", g, err)
	}
}
