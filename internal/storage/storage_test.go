// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gocloud.dev/blob/memblob"

	"github.com/jraddaoui/provenant/internal/ocfl"
)

func TestPublishResumeConflictAndIsolation(t *testing.T) {
	ctx := context.Background()
	b := memblob.OpenBucket(nil)
	defer b.Close()
	s, err := New(b, "application/")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "abc")
	os.MkdirAll(filepath.Join(dir, "v1/content"), 0o700)
	for name, value := range map[string]string{"0=ocfl_object_1.1": "ocfl_object_1.1\n", "inventory.json": "inventory", "v1/content/a": "payload"} {
		os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600)
	}
	c := ocfl.Created{Directory: dir, RootDirectory: root, ObjectPath: "abc"}
	b.WriteAll(ctx, "other/keep", []byte("keep"), nil)
	if err := s.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
	b.WriteAll(ctx, "application/ocfl/abc/v1/content/a", []byte("conflict"), nil)
	if err := s.Publish(ctx, c); !errors.Is(err, ocfl.ErrConflict) {
		t.Fatalf("expected conflict: %v", err)
	}
	if err := s.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, _ := b.Exists(ctx, "other/keep"); !ok {
		t.Fatal("reset escaped prefix")
	}
	for _, p := range []string{"", "/", "../", "a/../b/", "uploads", "a//b/"} {
		if _, err := New(b, p); err == nil {
			t.Errorf("unsafe prefix %q", p)
		}
	}
}
