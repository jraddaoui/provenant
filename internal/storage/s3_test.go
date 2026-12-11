// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
package storage

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	"gocloud.dev/blob/s3blob"

	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/ocfl/ocflgo"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestS3InterruptedAndDelayedPublication(t *testing.T) {
	raw := os.Getenv("PROVENANT_S3_URL")
	if raw == "" {
		t.Skip("set PROVENANT_S3_URL for local S3 fault acceptance")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	var mode atomic.Int32
	mode.Store(1)
	blocked := make(chan struct{})
	release := make(chan struct{})
	var caught atomic.Bool
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "PUT" && strings.Contains(r.URL.Path, "/v1/") {
			if mode.Load() == 1 && strings.HasSuffix(r.URL.Path, "/v1/inventory.json") {
				return nil, errors.New("injected writer close failure")
			}
			if mode.Load() == 2 && caught.CompareAndSwap(false, true) {
				close(blocked)
				select {
				case <-release:
				case <-r.Context().Done():
					return nil, r.Context().Err()
				}
			}
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	cfg, err := awsconfig.LoadDefaultConfig(
		ctx,
		awsconfig.WithRegion(u.Query().Get("region")),
		awsconfig.WithHTTPClient(client),
		awsconfig.WithRetryMaxAttempts(1),
	)
	if err != nil {
		t.Fatal(err)
	}
	sc := s3.NewFromConfig(
		cfg,
		func(o *s3.Options) { o.BaseEndpoint = aws.String(u.Query().Get("endpoint")); o.UsePathStyle = true },
	)
	b, err := s3blob.OpenBucketV2(ctx, sc, u.Host, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	store, _ := New(b, "acceptance/"+uuid.NewString()+"/")
	defer store.Clear(context.WithoutCancel(ctx))
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "payload"), []byte("stable bytes"), 0o600)
	req := ocfl.CreateRequest{
		Source:    src,
		Workspace: t.TempDir(),
		ID:        "urn:uuid:" + uuid.NewString(),
		Created:   time.Now().UTC().Truncate(time.Second),
		Agent:     "Provenant",
	}
	obj, err := (ocflgo.Engine{}).Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Publish(ctx, obj); err == nil {
		t.Fatal("writer close failure ignored")
	}
	remote, _ := store.Object(obj.ObjectPath)
	names, err := remote.List(ctx)
	if err != nil || len(names) == 0 {
		t.Fatal("expected partial publication", err)
	}
	for _, name := range names {
		if name == "0=ocfl_object_1.1" {
			t.Fatal("declaration written before content completed")
		}
	}
	mode.Store(0)
	if err = store.Publish(ctx, obj); err != nil {
		t.Fatal(err)
	}
	if err = store.Publish(ctx, obj); err != nil {
		t.Fatal(err)
	}
	// Fresh ID: the earlier attempt resumes only after a later attempt completes.
	req.ID = "urn:uuid:" + uuid.NewString()
	req.Workspace = t.TempDir()
	obj, err = (ocflgo.Engine{}).Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	mode.Store(2)
	done := make(chan error, 1)
	go func() { done <- store.Publish(ctx, obj) }()
	select {
	case <-blocked:
	case <-time.After(15 * time.Second):
		t.Fatal("did not delay earlier write")
	}
	if err = store.Publish(ctx, obj); err != nil {
		close(release)
		t.Fatal(err)
	}
	close(release)
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	// Cancellation must fail visibly and leave a resumable destination.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err = store.Publish(canceled, obj); err == nil {
		t.Fatal("cancellation ignored")
	}
	if err = store.Publish(ctx, obj); err != nil {
		t.Fatal(err)
	}
	t.Log(
		"S3 partial transfer, close error, repeated/resumed publication, delayed earlier write and cancellation passed",
	)
}
