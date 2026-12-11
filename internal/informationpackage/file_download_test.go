// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package informationpackage

import (
	"bytes"
	"context"
	"crypto/sha512"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/go-logr/logr"
	"github.com/google/uuid"
	"gocloud.dev/blob"
	"gocloud.dev/blob/memblob"

	transport "github.com/jraddaoui/provenant/internal/api"
	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/ocfl/ocflgo"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/storage"
	"github.com/jraddaoui/provenant/internal/testfixture"
)

func fileDownloadFixture(t *testing.T) (*Service, *blob.Bucket, map[string][]byte, *persistence.InformationPackage) {
	t.Helper()
	b := memblob.OpenBucket(nil)
	t.Cleanup(func() { _ = b.Close() })
	store, err := storage.New(b, "app/")
	if err != nil {
		t.Fatal(err)
	}
	files, digest := testfixture.TwoVersions()
	files["extensions/example/nested/a +%#?\"\u00e9.txt"] = []byte("extension bytes")
	files["extensions/example/empty.txt"] = []byte{}
	for name, data := range files {
		if err := b.WriteAll(t.Context(), "app/ocfl/object/"+name, data, nil); err != nil {
			t.Fatal(err)
		}
	}
	id := uuid.MustParse("52ae77ad-9ac9-4450-a28d-d6044d01f7f0")
	row := &persistence.InformationPackage{
		UUID:            id,
		Status:          enums.StatusCompleted,
		ObjectID:        testfixture.ObjectID,
		ObjectPath:      "object",
		InventoryDigest: digest,
		Version:         "v2",
	}
	svc := &Service{
		Persistence: &testPersistence{rows: map[uuid.UUID]*persistence.InformationPackage{id: row}},
		Storage:     store,
		OCFL:        ocflgo.Engine{},
		Logger:      logr.Discard(),
	}
	return svc, b, files, row
}

func TestIndividualFileDownloads(t *testing.T) {
	svc, _, files, row := fileDownloadFixture(t)
	handler := transport.Handler(svc, logr.Discard())
	get := func(version, name string) *httptest.ResponseRecorder {
		t.Helper()
		q := url.Values{"path": {name}}
		if version != "" {
			q.Set("version", version)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(
			res,
			httptest.NewRequest(
				http.MethodGet,
				"/information-packages/"+row.UUID.String()+"/download?"+q.Encode(),
				nil,
			),
		)
		return res
	}
	for _, tc := range []struct{ version, name, want string }{
		{"v1", "changed.txt", "before"},
		{"v2", "changed.txt", "after"},
		{"v2", "same.txt", "same"},
		{"v2", "newname.txt", "renamed"},
		{"v1", "deleted.txt", "gone"},
	} {
		res := get(tc.version, tc.name)
		if res.Code != http.StatusOK || res.Body.String() != tc.want {
			t.Fatalf("%s/%s: %d body %q", tc.version, tc.name, res.Code, res.Body.String())
		}
		if res.Header().Get("Content-Type") != "application/octet-stream" {
			t.Fatalf("file is not an attachment: %v", res.Header())
		}
	}
	for name, want := range files {
		res := get("", name)
		if res.Code != http.StatusOK || !bytes.Equal(res.Body.Bytes(), want) {
			t.Fatalf("physical file %s: %d, bytes differ", name, res.Code)
		}
		typ, params, err := mime.ParseMediaType(res.Header().Get("Content-Disposition"))
		if err != nil || typ != "attachment" || params["filename"] != path.Base(name) {
			t.Fatalf("unsafe or wrong filename for %s: %v", name, res.Header())
		}
	}
	for _, tc := range []struct {
		version, name string
		status        int
	}{
		{"v2", "oldname.txt", 404},
		{"v2", "deleted.txt", 404},
		{"v2", "inventory.json", 404},
		{"", "v1/content", 404},
		{"", "missing.txt", 404},
		{"v3", "same.txt", 404},
		{"latest", "same.txt", 400},
		{"", "../other/private.txt", 400},
		{"", "/inventory.json", 400},
		{"", "v1/../inventory.json", 400},
		{"", "v1\\content", 400},
		{"", "inventory.json\r\nX-Test: bad", 400},
	} {
		if res := get(tc.version, tc.name); res.Code != tc.status {
			t.Errorf("%q/%q: got %d want %d", tc.version, tc.name, res.Code, tc.status)
		}
	}
	row.Status = enums.StatusProcessing
	if res := get("v1", "same.txt"); res.Code != http.StatusConflict {
		t.Errorf("unfinished download: %d", res.Code)
	}
}

func TestIndividualFileCorruptionAbortsHTTP(t *testing.T) {
	svc, b, _, row := fileDownloadFixture(t)
	name := fmt.Sprintf("v1/content/%x", sha512.Sum512([]byte("same")))
	if err := b.WriteAll(t.Context(), "app/ocfl/object/"+name, []byte("evil"), nil); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(transport.Handler(svc, logr.Discard()))
	defer server.Close()
	res, err := server.Client().
		Get(server.URL + "/information-packages/" + row.UUID.String() + "/download?version=v2&path=same.txt")
	if err != nil {
		return
	} // An abort before headers is also an unsuccessful download.
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err == nil && res.StatusCode == http.StatusOK {
		t.Fatalf("corruption completed a download: %q", body)
	}
	if strings.EqualFold(res.Header.Get("Content-Type"), "application/zip") {
		t.Fatal("individual download returned ZIP")
	}
}

type downloadTestReader struct {
	io.Reader
	closeErr error
	closes   int
}

func (r *downloadTestReader) Close() error { r.closes++; return r.closeErr }

func TestIndividualFileStreamFailures(t *testing.T) {
	data := bytes.Repeat([]byte("payload"), 20000)
	digest := fmt.Sprintf("%x", sha512.Sum512(data))
	failure := errors.New("injected failure")
	for _, kind := range []string{"success", "digest", "inventory", "cancellation", "read", "close", "disconnect"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			src := &downloadTestReader{Reader: bytes.NewReader(data)}
			var output bytes.Buffer
			var dst io.Writer = &output
			expected := digest
			check := func() error { return nil }
			switch kind {
			case "digest":
				expected = "wrong"
			case "inventory":
				check = func() error { return failure }
			case "cancellation":
				check = func() error { cancel(); return nil }
			case "read":
				src.Reader = io.MultiReader(bytes.NewReader(data[:50000]), iotest.ErrReader(failure))
			case "close":
				src.closeErr = failure
			case "disconnect":
				dst = disconnectedWriter{}
			}
			err := streamFile(ctx, dst, src, expected, check)
			if src.closes != 1 {
				t.Fatalf("closed reader %d times", src.closes)
			}
			if kind == "success" {
				if err != nil || !bytes.Equal(output.Bytes(), data) {
					t.Fatalf("stream lost bytes: %v", err)
				}
			} else if err == nil || output.Len() >= len(data) {
				t.Fatalf("failed stream finished content: err=%v bytes=%d", err, output.Len())
			}
		})
	}
}
