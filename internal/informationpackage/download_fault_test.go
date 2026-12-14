// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package informationpackage

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	"gocloud.dev/blob/s3blob"

	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/storage"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type brokenBody struct {
	io.ReadCloser
	closed *atomic.Bool
}

func (r brokenBody) Read(b []byte) (int, error) {
	n, err := r.ReadCloser.Read(b[:min(4, len(b))])
	if n > 0 {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}
func (r brokenBody) Close() error { r.closed.Store(true); return r.ReadCloser.Close() }

type disconnectedWriter struct{}

func (disconnectedWriter) Write([]byte) (int, error) { return 0, errors.New("client disconnected") }

func TestS3DownloadReadFailureAndDisconnect(t *testing.T) {
	raw := os.Getenv("PROVENANT_S3_URL")
	if raw == "" {
		t.Skip("requires disposable S3 endpoint")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	var broken, closed atomic.Bool
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		res, err := http.DefaultTransport.RoundTrip(r)
		if err == nil && broken.Load() && r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/payload") {
			res.Body = brokenBody{res.Body, &closed}
		}
		return res, err
	})}
	ctx := t.Context()
	cfg, err := awsconfig.LoadDefaultConfig(
		ctx,
		awsconfig.WithRegion(u.Query().Get("region")),
		awsconfig.WithHTTPClient(hc),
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
	prefix := "acceptance/" + uuid.NewString() + "/"
	store, err := storage.New(b, prefix)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Clear(context.WithoutCancel(ctx))
	data := bytes.Repeat([]byte("streamed data"), 1024)
	if err = b.WriteAll(ctx, prefix+"ocfl/object/payload", data, nil); err != nil {
		t.Fatal(err)
	}
	src, _ := store.Object("object")
	files := []ocfl.File{{Name: "payload", Path: "payload", SHA512: fmt.Sprintf("%x", sha512.Sum512(data))}}
	broken.Store(true)
	var out bytes.Buffer
	if err = streamZIP(ctx, &out, src, "content/", files, func() error { return nil }); err == nil {
		t.Fatal("S3 read failure hidden")
	}
	if !closed.Load() {
		t.Fatal("S3 body not closed")
	}
	if _, err = zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len())); err == nil {
		t.Fatal("failed S3 read finalized ZIP")
	}
	broken.Store(false)
	if err = streamZIP(ctx, disconnectedWriter{}, src, "content/", files, func() error { return nil }); err == nil {
		t.Fatal("disconnect hidden")
	}
	t.Log("S3 read failure closes body and aborts ZIP; disconnected writer fails")
}
