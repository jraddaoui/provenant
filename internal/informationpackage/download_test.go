// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
package informationpackage

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/google/uuid"
	"gocloud.dev/blob/memblob"

	api "github.com/jraddaoui/provenant/internal/api/gen/information_packages"
	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/ocfl/ocflgo"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/storage"
	"github.com/jraddaoui/provenant/internal/testfixture"
)

func TestVersionAndFullDownloads(t *testing.T) {
	ctx := t.Context()
	b := memblob.OpenBucket(nil)
	defer b.Close()
	store, _ := storage.New(b, "app/")
	files, digest := testfixture.TwoVersions()
	for name, data := range files {
		if err := b.WriteAll(ctx, "app/ocfl/object/"+name, data, nil); err != nil {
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
		ExpectedDigest:  digest,
		Version:         "v2",
	}
	svc := Service{
		Persistence: &testPersistence{rows: map[uuid.UUID]*persistence.InformationPackage{id: row}},
		Storage:     store,
		OCFL:        ocflgo.Engine{},
	}
	for version, want := range map[string]map[string]string{"v1": {"content/same.txt": "same", "content/changed.txt": "before", "content/oldname.txt": "renamed", "content/deleted.txt": "gone"}, "v2": {"content/same.txt": "same", "content/changed.txt": "after", "content/newname.txt": "renamed"}} {
		result, body, err := svc.Download(ctx, &api.DownloadPayload{UUID: id.String(), Version: &version})
		if err != nil {
			t.Fatal(err)
		}
		wantName := `attachment; filename="` + id.String() + "-" + version + `-content.zip"`
		if result.ContentType != "application/zip" || result.ContentDisposition != wantName {
			t.Fatalf("unexpected version download headers: %+v", result)
		}
		data, err := io.ReadAll(body)
		body.Close()
		if err != nil {
			t.Fatal(err)
		}
		got := unzip(t, data)
		if len(got) != len(want) {
			t.Fatalf("version %s contains wrong state", version)
		}
		for n, v := range want {
			if string(got[n]) != v {
				t.Fatalf("version %s lost %s", version, n)
			}
		}
	}
	_, body, err := svc.Download(ctx, &api.DownloadPayload{UUID: id.String()})
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(body)
	body.Close()
	if err != nil {
		t.Fatal(err)
	}
	got := unzip(t, data)
	if len(got) != len(files) {
		t.Fatal("full export missing entries")
	}
	for n, v := range files {
		if !bytes.Equal(got["object/"+n], v) {
			t.Fatalf("full export changed %s", n)
		}
	}
	for _, version := range []string{"v3", "latest", "../v1", ""} {
		if _, body, err := svc.Download(ctx, &api.DownloadPayload{UUID: id.String(), Version: &version}); err == nil {
			body.Close()
			t.Fatalf("accepted selector %q", version)
		}
	}
	row.Status = enums.StatusProcessing
	if _, _, err := svc.Download(ctx, &api.DownloadPayload{UUID: id.String()}); err == nil {
		t.Fatal("unfinished object exported")
	}
	row.Status = enums.StatusCompleted
	// A changed pinned inventory must abort the ZIP, without a central directory.
	_, body, err = svc.Download(ctx, &api.DownloadPayload{UUID: id.String()})
	if err != nil {
		t.Fatal(err)
	}
	b.WriteAll(ctx, "app/ocfl/object/inventory.json", []byte("changed"), nil)
	data, err = io.ReadAll(body)
	body.Close()
	if err == nil {
		t.Fatal("changed inventory produced successful stream")
	}
	if _, err = zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
		t.Fatal("failed export finished central directory")
	}
	b.WriteAll(ctx, "app/ocfl/object/inventory.json", files["inventory.json"], nil)
	c, cancel := context.WithCancel(ctx)
	_, body, err = svc.Download(c, &api.DownloadPayload{UUID: id.String()})
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err = io.ReadAll(body); err == nil {
		t.Fatal("canceled export succeeded")
	}
	body.Close()
}

func unzip(t *testing.T, b []byte) map[string][]byte {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name], err = io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}
