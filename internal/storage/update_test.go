// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gocloud.dev/blob/memblob"

	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/ocfl/ocflgo"
)

func TestUpdatePublicationResumesAndNeverRewinds(t *testing.T) {
	ctx := t.Context()
	b := memblob.OpenBucket(nil)
	defer b.Close()
	s, _ := New(b, "test/")
	// memblob has no conditional replacement API. The S3 test separately
	// verifies stale ETags against the real storage service.
	s.rootWriter = func(ctx context.Context, key string, data []byte, _ string) error {
		return b.WriteAll(ctx, key, data, nil)
	}
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "one.txt"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	engine := ocflgo.Engine{}
	first, err := engine.Create(
		ctx,
		ocfl.CreateRequest{
			Source:    src,
			Workspace: t.TempDir(),
			ID:        "urn:uuid:52ae77ad-9ac9-4450-a28d-d6044d01f7f0",
			Agent:     "Provenant",
			Created:   time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, first); err != nil {
		t.Fatal(err)
	}
	object, _ := s.Object(first.ObjectPath)
	before, _ := b.ReadAll(ctx, object.Prefix+"v1/inventory.json")
	base := t.TempDir()
	if err := s.DownloadBase(ctx, first.ObjectPath, "v1", first.InventoryDigest, first.ID, base, engine); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "one.txt"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := engine.Update(
		ctx,
		ocfl.UpdateRequest{
			Directory:   base,
			Source:      src,
			ID:          first.ID,
			ObjectPath:  first.ObjectPath,
			BaseVersion: "v1",
			BaseDigest:  first.InventoryDigest,
			Agent:       "Provenant",
			Created:     time.Date(2026, 12, 11, 12, 1, 0, 0, time.UTC),
			Change:      ocfl.Change{Kind: ocfl.ModifyObject, Path: "one.txt", Names: []string{"one.txt"}},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a lost response after the root inventory write, before its sidecar.
	entries, err := localFiles(ctx, second.Directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.name == "inventory.json.sha512" {
			continue
		}
		data, err := os.ReadFile(e.path)
		if err != nil {
			t.Fatal(err)
		}
		if err := b.WriteAll(ctx, object.Prefix+e.name, data, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DownloadBase(
		ctx,
		first.ObjectPath,
		"v1",
		first.InventoryDigest,
		first.ID,
		t.TempDir(),
		engine,
	); err != nil {
		t.Fatalf("cannot recover base after partial publication: %v", err)
	}
	for range 2 {
		if err := s.PublishUpdate(ctx, second, "v1", first.InventoryDigest); err != nil {
			t.Fatal(err)
		}
	}
	after, _ := b.ReadAll(ctx, object.Prefix+"v1/inventory.json")
	if string(before) != string(after) {
		t.Fatal("changed old inventory")
	}
	if _, err := engine.Read(ctx, object, second.InventoryDigest, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := b.WriteAll(ctx, object.Prefix+"inventory.json", []byte("future or unexpected head"), nil); err != nil {
		t.Fatal(err)
	}
	if err := s.PublishUpdate(ctx, second, "v1", first.InventoryDigest); err == nil {
		t.Fatal("overwrote unexpected head")
	}
	got, _ := b.ReadAll(ctx, object.Prefix+"inventory.json")
	if string(got) != "future or unexpected head" {
		t.Fatal("rewound newer head")
	}
}
