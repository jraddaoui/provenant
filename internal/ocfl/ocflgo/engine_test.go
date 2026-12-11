// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package ocflgo

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jraddaoui/provenant/internal/ocfl"
)

func TestCreatePreservesLogicalStateAndStableInventory(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	files := map[string]string{
		".hidden":                "hidden",
		".meta/file":             "metadata",
		"nested/zero":            "",
		"duplicate":              "hello",
		"nested/caf\u00e9.txt":   "hello",
		"nested/file.txt":        "nested bytes",
		"other/file.txt":         "other bytes",
		"nested/uniqu\u00e9.txt": "unique unicode bytes",
	}
	for name, value := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(src, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	engine := Engine{}
	req := ocfl.CreateRequest{
		Source:    src,
		Workspace: t.TempDir(),
		ID:        "urn:uuid:52ae77ad-9ac9-4450-a28d-d6044d01f7f0",
		Created:   time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
		Agent:     "Provenant",
	}
	first, err := engine.Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Workspace = t.TempDir()
	second, err := engine.Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if first.InventoryDigest != second.InventoryDigest || first.Version != "v1" {
		t.Fatalf("unstable object: %+v %+v", first, second)
	}
	view, err := engine.Read(ctx, localReader{first.Directory}, first.InventoryDigest, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	versions := view.Versions()
	if len(versions) != 1 || versions[0].ID != "v1" || !versions[0].Created.Equal(req.Created) {
		t.Fatalf("versions: %+v", versions)
	}
	snapshot, err := view.OpenVersion(ctx, "v1")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	err = fs.WalkDir(snapshot, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		count++
		got, err := fs.ReadFile(snapshot, name)
		if err != nil {
			return err
		}
		if string(got) != files[name] {
			t.Errorf("wrong logical file %s", name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != len(files) {
		t.Fatalf("lost files: %d", count)
	}
	stored, err := view.Files("v1")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range stored {
		name := file.Name
		if name == "nested/caf\u00e9.txt" {
			name = "duplicate"
		}
		if want := "v1/content/" + name; file.Path != want {
			t.Errorf("physical path for %q: got %q, want %q", file.Name, file.Path, want)
		}
		got, err := os.ReadFile(filepath.Join(first.Directory, filepath.FromSlash(file.Path)))
		if err != nil || string(got) != files[file.Name] {
			t.Errorf("wrong physical bytes for %q: %q, %v", file.Name, got, err)
		}
	}
	if got := len(view.Manifest()); got != len(files)-1 {
		t.Errorf("identical content must be stored once: got %d content files", got)
	}
	if _, err := view.OpenVersion(ctx, "v2"); err == nil {
		t.Fatal("accepted missing version")
	}
	if _, err := engine.Read(ctx, localReader{first.Directory}, "bad", req.ID); err == nil {
		t.Fatal("accepted changed inventory")
	}
}
