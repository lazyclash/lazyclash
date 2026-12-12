package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveRequiresUnchangedRegularContents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata")
	if err := Replace(path, []byte("private-data"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, expected := range [][]byte{nil, []byte("older-data")} {
		if err := Remove(path, expected); err == nil {
			t.Fatal("unguarded deletion succeeded")
		}
	}
	if err := Remove(path, []byte("private-data")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unchanged file was not removed")
	}
}

func TestExplicitFileLimitPreservesGuards(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata")
	old, next := []byte("1234"), []byte("next")
	const limit = 4
	if err := ReplaceWithLimit(path, []byte("12345"), nil, 0600, limit); !errors.Is(err, ErrFileSize) {
		t.Fatal("oversized record created")
	}
	if err := ReplaceWithLimit(path, old, nil, 0600, limit); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceWithLimit(path, nil, old, 0600, limit-1); !errors.Is(err, ErrFileSize) {
		t.Fatal("compared an oversized previous record")
	}
	if err := ReplaceWithLimit(path, []byte("12345"), old, 0600, limit); !errors.Is(err, ErrFileSize) {
		t.Fatal("oversized replacement accepted")
	}
	if err := ReplaceWithLimit(path, next, old, 0600, limit); err != nil {
		t.Fatal(err)
	}
	link := path + ".link"
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceWithLimit(link, old, next, 0600, limit); err == nil {
		t.Fatal("replaced a symlink")
	}
	if err := RemoveWithLimit(link, next, limit); err == nil {
		t.Fatal("removed a symlink")
	}
	for _, expected := range [][]byte{nil, old} {
		if err := RemoveWithLimit(path, expected, limit); err == nil {
			t.Fatal("removed a changed or unverified record")
		}
	}
	if err := RemoveWithLimit(path, next, limit-1); !errors.Is(err, ErrFileSize) {
		t.Fatal("removed an oversized record")
	}
	if err := RemoveWithLimit(path, next, limit); err != nil {
		t.Fatal(err)
	}
}

func TestReadObservedRequiresOriginalRegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ReadObserved(path, info, info.Size()); err != nil || string(got) != "original" {
		t.Fatalf("exact limit: %q, %v", got, err)
	}
	if err := os.Truncate(path, info.Size()+1); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadObserved(path, info, info.Size()); err == nil {
		t.Fatal("accepted a file that grew after inspection")
	}
	if err := os.Rename(path, path+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replaced"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadObserved(path, info, info.Size()); err == nil {
		t.Fatal("accepted an equal-sized replacement")
	}
}
