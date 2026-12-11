// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	buckettools "go.artefactual.dev/tools/bucket"
)

func TestS3UpdateRejectsDelayedRootWrite(t *testing.T) {
	raw := os.Getenv("PROVENANT_S3_URL")
	if raw == "" {
		t.Skip("requires an explicitly configured disposable S3 endpoint")
	}
	ctx := t.Context()
	b, err := buckettools.NewWithConfig(ctx, &buckettools.Config{URL: raw})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s, _ := New(b, "acceptance/"+uuid.NewString()+"/")
	defer s.Clear(context.WithoutCancel(ctx))
	key := s.Prefix + "inventory.json"
	if err := b.WriteAll(ctx, key, []byte("base"), nil); err != nil {
		t.Fatal(err)
	}
	attrs, err := b.Attributes(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.replaceRoot(ctx, key, []byte("first"), attrs.ETag); err != nil {
		t.Fatalf("conditional replacement failed: %v", err)
	}
	if err := s.replaceRoot(ctx, key, []byte("delayed stale write"), attrs.ETag); err == nil {
		t.Fatal("accepted stale root replacement")
	}
	got, err := b.ReadAll(ctx, key)
	if err != nil || string(got) != "first" {
		t.Fatalf("rewound root: %q %v", got, err)
	}
}
