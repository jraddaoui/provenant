// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gocloud.dev/blob/memblob"

	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/ocfl/ocflgo"
)

func TestDelayedAndRepeatedCreateOnlyPublication(t *testing.T) {
	ctx := t.Context()
	b := memblob.OpenBucket(nil)
	defer b.Close()
	s, _ := New(b, "app/")
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "file"), []byte("stable"), 0o600)
	req := ocfl.CreateRequest{
		Source:    src,
		Workspace: t.TempDir(),
		ID:        "urn:uuid:52ae77ad-9ac9-4450-a28d-d6044d01f7f0",
		Created:   time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
		Agent:     "Provenant",
	}
	a, err := (ocflgo.Engine{}).Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Workspace = t.TempDir()
	later, err := (ocflgo.Engine{}).Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	// Model an earlier attempt resuming after its successor has published.
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() { <-release; done <- s.Publish(ctx, a) }()
	if err = s.Publish(ctx, later); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	// Concurrent identical retries may overwrite only the same immutable bytes.
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Go(func() { errs <- s.Publish(ctx, a) })
	}
	wg.Wait()
	close(errs)
	for err = range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if err = s.Publish(c, a); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation ignored: %v", err)
	}
	obj, _ := s.Object(a.ObjectPath)
	files, err := obj.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b.WriteAll(ctx, obj.Prefix+"unexpected", []byte("foreign"), nil)
	if err = s.Publish(ctx, a); !errors.Is(err, ocfl.ErrConflict) {
		t.Fatal("unexpected key accepted", err)
	}
	if len(files) == 0 {
		t.Fatal("no stored object")
	}
}
