// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package ocflgo

import (
	"bytes"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"testing"
	"time"

	"github.com/jraddaoui/provenant/internal/ocfl"
)

func TestIdenticalReplacementPreservesVersionAndInventory(t *testing.T) {
	for _, kind := range []ocfl.ChangeKind{ocfl.EditMetadata, ocfl.ModifyObject} {
		for _, value := range []string{"original", ""} {
			t.Run(string(kind)+"/"+value, func(t *testing.T) {
				source := t.TempDir()
				if err := os.WriteFile(filepath.Join(source, "file.txt"), []byte(value), 0o600); err != nil {
					t.Fatal(err)
				}
				created := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
				engine := Engine{}
				first, err := engine.Create(t.Context(), ocfl.CreateRequest{
					Source: source, Workspace: t.TempDir(), ID: "urn:uuid:52ae77ad-9ac9-4450-a28d-d6044d01f7f0",
					Agent: "Provenant", Created: created,
				})
				if err != nil {
					t.Fatal(err)
				}
				before, err := os.ReadFile(filepath.Join(first.Directory, "inventory.json"))
				if err != nil {
					t.Fatal(err)
				}
				request := ocfl.UpdateRequest{
					Directory:   first.Directory,
					Source:      source,
					ID:          first.ID,
					ObjectPath:  first.ObjectPath,
					BaseVersion: first.Version,
					BaseDigest:  first.InventoryDigest,
					Agent:       "Provenant",
					Created:     created.Add(time.Minute),
					Change:      ocfl.Change{Kind: kind, Path: "file.txt", Names: []string{"file.txt"}},
				}
				for range 2 {
					result, err := engine.Update(t.Context(), request)
					if err != nil || result.Version != first.Version ||
						result.InventoryDigest != first.InventoryDigest {
						t.Fatalf("identical replacement created a version: %+v, %v", result, err)
					}
				}
				after, err := os.ReadFile(filepath.Join(first.Directory, "inventory.json"))
				if err != nil || !bytes.Equal(before, after) {
					t.Fatal("changed inventory for identical replacement", err)
				}
				if _, err := os.Stat(filepath.Join(first.Directory, "v2")); !os.IsNotExist(err) {
					t.Fatal("created an empty version directory", err)
				}
			})
		}
	}
}

func TestUpdateAllChangesPreserveHistoryAndStableInventory(t *testing.T) {
	for _, kind := range []ocfl.ChangeKind{ocfl.AddObject, ocfl.AddMetadata, ocfl.EditMetadata, ocfl.ModifyObject} {
		t.Run(string(kind), func(t *testing.T) {
			ctx := t.Context()
			source := t.TempDir()
			if err := os.Mkdir(filepath.Join(source, "folder"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(source, "folder", "old.txt"), []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
			created := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
			first, err := (Engine{}).Create(
				ctx,
				ocfl.CreateRequest{
					Source:    source,
					Workspace: t.TempDir(),
					ID:        "urn:uuid:52ae77ad-9ac9-4450-a28d-d6044d01f7f0",
					Agent:     "Provenant",
					Created:   created,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			original, err := os.ReadFile(filepath.Join(first.Directory, "v1", "inventory.json"))
			if err != nil {
				t.Fatal(err)
			}
			name, target := "new.bin", "folder/new/nested"
			if !kind.Addition() {
				name, target = "old.txt", "folder/old.txt"
			}
			uploads := t.TempDir()
			if err := os.WriteFile(filepath.Join(uploads, name), []byte("new"), 0o600); err != nil {
				t.Fatal(err)
			}
			r := ocfl.UpdateRequest{
				Directory:   first.Directory,
				Source:      uploads,
				ID:          first.ID,
				ObjectPath:  first.ObjectPath,
				BaseVersion: "v1",
				BaseDigest:  first.InventoryDigest,
				Agent:       "Provenant",
				Created:     created.Add(time.Minute),
				Change:      ocfl.Change{Kind: kind, Path: target, Names: []string{name}},
			}
			second, err := (Engine{}).Update(ctx, r)
			if err != nil {
				t.Fatal(err)
			}
			view, err := (Engine{}).Read(ctx, localReader{second.Directory}, second.InventoryDigest, first.ID)
			if err != nil {
				t.Fatal(err)
			}
			if second.Version != "v2" || len(view.Versions()) != 2 {
				t.Fatalf("wrong history: %+v", second)
			}
			v1, err := view.OpenVersion(ctx, "v1")
			if err != nil {
				t.Fatal(err)
			}
			old, err := fs.ReadFile(v1, "folder/old.txt")
			if err != nil || string(old) != "old" {
				t.Fatalf("changed old bytes: %q %v", old, err)
			}
			v2, err := view.OpenVersion(ctx, "v2")
			if err != nil {
				t.Fatal(err)
			}
			destination := target
			if kind.Addition() {
				destination = path.Join(target, name)
			}
			got, err := fs.ReadFile(v2, destination)
			if err != nil || string(got) != "new" {
				t.Fatalf("wrong new bytes: %q %v", got, err)
			}
			physical, err := os.ReadFile(
				filepath.Join(first.Directory, "v2", "content", filepath.FromSlash(destination)),
			)
			if err != nil || string(physical) != "new" {
				t.Fatalf("new content did not preserve its original path: %q %v", physical, err)
			}
			retained, err := os.ReadFile(filepath.Join(first.Directory, "v1", "inventory.json"))
			if err != nil || string(retained) != string(original) {
				t.Fatal("changed old inventory")
			}
			if _, err := (Engine{}).Update(ctx, r); err == nil {
				t.Fatal("accepted stale base")
			}
			// Rebuilding from the same immutable base must reproduce the inventory.
			rebuilt, err := (Engine{}).Create(
				ctx,
				ocfl.CreateRequest{
					Source:    source,
					Workspace: t.TempDir(),
					ID:        first.ID,
					Agent:     "Provenant",
					Created:   created,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			r.Directory = rebuilt.Directory
			retry, err := (Engine{}).Update(ctx, r)
			if err != nil || retry.InventoryDigest != second.InventoryDigest {
				t.Fatalf("unstable retry: %+v %v", retry, err)
			}
		})
	}
}

func TestUpdateReusesOriginalContentPaths(t *testing.T) {
	ctx := t.Context()
	source := t.TempDir()
	if err := os.Mkdir(filepath.Join(source, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "folder", "original.txt"), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	created := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	engine := Engine{}
	first, err := engine.Create(ctx, ocfl.CreateRequest{
		Source: source, Workspace: t.TempDir(),
		ID: "urn:uuid:52ae77ad-9ac9-4450-a28d-d6044d01f7f0", Agent: "Provenant", Created: created,
	})
	if err != nil {
		t.Fatal(err)
	}
	uploads := t.TempDir()
	if err := os.WriteFile(filepath.Join(uploads, "copy.txt"), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	request := ocfl.UpdateRequest{
		Directory: first.Directory, Source: uploads, ID: first.ID, ObjectPath: first.ObjectPath,
		BaseVersion: "v1", BaseDigest: first.InventoryDigest, Agent: "Provenant", Created: created.Add(time.Minute),
		Change: ocfl.Change{Kind: ocfl.AddMetadata, Path: "folder", Names: []string{"copy.txt"}},
	}
	second, err := engine.Update(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	view, err := engine.Read(ctx, localReader{first.Directory}, second.InventoryDigest, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	files, err := view.Files("v2")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || len(view.Manifest()) != 1 {
		t.Fatalf("duplicate content was not reused: %+v, %+v", files, view.Manifest())
	}
	for _, file := range files {
		if file.Path != "v1/content/folder/original.txt" {
			t.Errorf("unexpected reused path for %q: %q", file.Name, file.Path)
		}
	}
	request.BaseVersion, request.BaseDigest = "v2", second.InventoryDigest
	request.Change = ocfl.Change{Kind: ocfl.EditMetadata, Path: "folder/copy.txt", Names: []string{"copy.txt"}}
	unchanged, err := engine.Update(ctx, request)
	if err != nil || unchanged.Version != "v2" || unchanged.InventoryDigest != second.InventoryDigest {
		t.Fatalf("identical reused content created a version: %+v, %v", unchanged, err)
	}
	if err := os.WriteFile(filepath.Join(uploads, "original.txt"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	request.BaseVersion = "v2"
	request.BaseDigest = second.InventoryDigest
	request.Created = created.Add(2 * time.Minute)
	request.Change = ocfl.Change{Kind: ocfl.ModifyObject, Path: "folder/original.txt", Names: []string{"original.txt"}}
	third, err := engine.Update(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	view, err = engine.Read(ctx, localReader{first.Directory}, third.InventoryDigest, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	files, err = view.Files("v3")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || len(view.Manifest()) != 2 {
		t.Fatalf("replacement lost content or aliases: %+v, %+v", files, view.Manifest())
	}
	wantPaths := map[string]string{
		"folder/copy.txt":     "v1/content/folder/original.txt",
		"folder/original.txt": "v3/content/folder/original.txt",
	}
	for _, file := range files {
		if file.Path != wantPaths[file.Name] {
			t.Errorf("unexpected path for %q: %q", file.Name, file.Path)
		}
	}
	for name, want := range map[string]string{
		"v1/content/folder/original.txt": "original",
		"v3/content/folder/original.txt": "changed",
	} {
		got, err := os.ReadFile(filepath.Join(first.Directory, filepath.FromSlash(name)))
		if err != nil || string(got) != want {
			t.Errorf("wrong bytes at %q: %q, %v", name, got, err)
		}
	}
	// Replacing with bytes already stored elsewhere still changes logical state.
	if err := os.WriteFile(filepath.Join(uploads, "original.txt"), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	request.BaseVersion, request.BaseDigest = "v3", third.InventoryDigest
	request.Created = created.Add(3 * time.Minute)
	fourth, err := engine.Update(ctx, request)
	if err != nil || fourth.Version != "v4" || fourth.InventoryDigest == third.InventoryDigest {
		t.Fatalf("changed replacement reusing stored bytes was skipped: %+v, %v", fourth, err)
	}
	view, err = engine.Read(ctx, localReader{first.Directory}, fourth.InventoryDigest, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	files, err = view.Files("v4")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.Path != "v1/content/folder/original.txt" {
			t.Fatalf("replacement did not reuse stored bytes: %+v", file)
		}
	}
}
