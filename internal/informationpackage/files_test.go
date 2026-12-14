// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package informationpackage

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/google/uuid"
	"gocloud.dev/blob/memblob"

	transport "github.com/jraddaoui/provenant/internal/api"
	api "github.com/jraddaoui/provenant/internal/api/gen/information_packages"
	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/ocfl/ocflgo"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/storage"
	"github.com/jraddaoui/provenant/internal/testfixture"
)

func TestFileBrowserCountsEachLogicalPath(t *testing.T) {
	for _, value := range []string{"shared", ""} {
		t.Run(value, func(t *testing.T) {
			ctx := t.Context()
			b := memblob.OpenBucket(nil)
			t.Cleanup(func() { _ = b.Close() })
			store, err := storage.New(b, "app/")
			if err != nil {
				t.Fatal(err)
			}
			source := t.TempDir()
			for _, name := range []string{"first.txt", "alias.txt"} {
				if err := os.WriteFile(filepath.Join(source, name), []byte(value), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			engine := ocflgo.Engine{}
			created, err := engine.Create(ctx, ocfl.CreateRequest{
				Source: source, Workspace: t.TempDir(), ID: testfixture.ObjectID,
				Created: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC), Agent: "Provenant",
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Publish(ctx, created); err != nil {
				t.Fatal(err)
			}
			id := uuid.New()
			row := &persistence.InformationPackage{
				UUID: id, Status: enums.StatusCompleted, ObjectID: testfixture.ObjectID,
				ObjectPath: created.ObjectPath, InventoryDigest: created.InventoryDigest, Version: "v1",
			}
			svc := &Service{
				Persistence: &testPersistence{rows: map[uuid.UUID]*persistence.InformationPackage{id: row}},
				Storage:     store, OCFL: engine, Logger: logr.Discard(),
			}
			version := "v1"
			listing, err := svc.Files(ctx, &api.FilesPayload{UUID: id.String(), Version: &version})
			if err != nil {
				t.Fatal(err)
			}
			if len(listing.Files) != 2 || listing.Size != int64(2*len(value)) {
				t.Fatalf("logical paths must each contribute their size, including zero: %+v", listing)
			}
		})
	}
}

func TestFileBrowserMatchesDownloads(t *testing.T) {
	ctx := t.Context()
	b := memblob.OpenBucket(nil)
	t.Cleanup(func() { _ = b.Close() })
	store, err := storage.New(b, "app/")
	if err != nil {
		t.Fatal(err)
	}
	files, digest := testfixture.TwoVersions()
	// Full browsing must include extension files, not only manifest content.
	files["extensions/example/nested/note.txt"] = []byte("extension")
	for name, data := range files {
		if err := b.WriteAll(ctx, "app/ocfl/object/"+name, data, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.WriteAll(ctx, "app/ocfl/other/private.txt", []byte("other object"), nil); err != nil {
		t.Fatal(err)
	}
	id := uuid.MustParse("52ae77ad-9ac9-4450-a28d-d6044d01f7f0")
	row := &persistence.InformationPackage{
		UUID: id, Status: enums.StatusCompleted, ObjectID: testfixture.ObjectID,
		ObjectPath: "object", InventoryDigest: digest, Version: "v2",
	}
	svc := &Service{
		Persistence: &testPersistence{rows: map[uuid.UUID]*persistence.InformationPackage{id: row}},
		Storage:     store, OCFL: ocflgo.Engine{}, Logger: logr.Discard(),
	}
	handler := transport.Handler(svc, logr.Discard())
	get := func(query string) *httptest.ResponseRecorder {
		t.Helper()
		res := httptest.NewRecorder()
		handler.ServeHTTP(
			res,
			httptest.NewRequest(http.MethodGet, "/information-packages/"+id.String()+"/files"+query, nil),
		)
		return res
	}
	for _, version := range []string{"", "v1", "v2"} {
		t.Run("export parity "+version, func(t *testing.T) {
			query, root := "", "object"
			p := &api.DownloadPayload{UUID: id.String()}
			if version != "" {
				query, root, p.Version = "?version="+version, "content", &version
			}
			res := get(query)
			if res.Code != http.StatusOK {
				t.Fatalf("files status %d: %s", res.Code, res.Body.String())
			}
			var listing struct {
				Root  string   `json:"root"`
				Files []string `json:"files"`
				Size  *int64   `json:"size"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &listing); err != nil {
				t.Fatal(err)
			}
			if listing.Root != root || !slices.IsSorted(listing.Files) {
				t.Fatalf("invalid listing: %+v", listing)
			}
			_, body, err := svc.Download(ctx, p)
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(body)
			_ = body.Close()
			if err != nil {
				t.Fatal(err)
			}
			entries := unzip(t, data)
			if len(entries) != len(listing.Files) {
				t.Fatalf("listed %d files, downloaded %d", len(listing.Files), len(entries))
			}
			var size int64
			for _, name := range listing.Files {
				if _, ok := entries[root+"/"+name]; !ok {
					t.Fatalf("listed file absent from export: %s", name)
				}
				size += int64(len(entries[root+"/"+name]))
			}
			if listing.Size == nil || *listing.Size != size {
				t.Fatalf("listing must report %d file bytes: %s", size, res.Body.String())
			}
		})
	}
	for _, version := range []string{"latest", "../v1", "v0", "v01"} {
		if res := get("?version=" + url.QueryEscape(version)); res.Code != http.StatusBadRequest {
			t.Errorf("selector %q: status %d", version, res.Code)
		}
	}
	if res := get("?version=v3"); res.Code != http.StatusNotFound {
		t.Errorf("unknown version: status %d", res.Code)
	}
	row.Status = enums.StatusProcessing
	if res := get(""); res.Code != http.StatusConflict {
		t.Errorf("unfinished object: status %d", res.Code)
	}
	row.Status = enums.StatusCompleted
	for name := range files {
		if len(name) > len("v1/content/") && name[:len("v1/content/")] == "v1/content/" {
			if err := b.Delete(ctx, "app/ocfl/object/"+name); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	for _, query := range []string{"", "?version=v1"} {
		if res := get(query); res.Code != http.StatusInternalServerError {
			t.Errorf("missing content (%s): status %d", query, res.Code)
		}
	}
	if err := b.WriteAll(ctx, "app/ocfl/object/inventory.json", []byte("changed"), nil); err != nil {
		t.Fatal(err)
	}
	if res := get(""); res.Code != http.StatusInternalServerError {
		t.Errorf("changed inventory: status %d", res.Code)
	}
}
