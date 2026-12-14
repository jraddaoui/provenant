// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package informationpackage

import (
	"context"
	"strings"
	"testing"

	"github.com/go-logr/logr"
	"github.com/google/uuid"
	"gocloud.dev/blob/memblob"

	api "github.com/jraddaoui/provenant/internal/api/gen/information_packages"
	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/ocfl/ocflgo"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/storage"
	"github.com/jraddaoui/provenant/internal/testfixture"
)

func TestUnchangedUpdateIsPublicOnlyAfterVerifiedCompletion(t *testing.T) {
	digest := strings.Repeat("a", 128)
	for _, scenario := range []string{"unchanged", "processing", "error", "unverified", "new version", "addition"} {
		t.Run(scenario, func(t *testing.T) {
			item := &persistence.InformationPackage{
				Status:          enums.StatusCompleted,
				Version:         "v2",
				InventoryDigest: digest,
				ExpectedDigest:  digest,
				UpdateRequest: &persistence.ObjectUpdate{
					BaseVersion: "v2",
					BaseDigest:  digest,
					Change:      ocfl.Change{Kind: ocfl.EditMetadata},
				},
			}
			switch scenario {
			case "processing":
				item.Status = enums.StatusProcessing
			case "error":
				item.Status = enums.StatusError
			case "unverified":
				item.ExpectedDigest = ""
			case "new version":
				item.Version = "v3"
			case "addition":
				item.UpdateRequest.Change.Kind = ocfl.AddMetadata
			}
			result := Public(item)
			if result.UpdateUnchanged == nil || *result.UpdateUnchanged != (scenario == "unchanged") {
				t.Fatalf("incorrect no-change outcome: %+v", result)
			}
		})
	}
}

func (s *testPersistence) ReserveUpdate(
	ctx context.Context,
	id uuid.UUID,
	r *persistence.ObjectUpdate,
) (*persistence.InformationPackage, error) {
	a, err := s.Read(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.Status != enums.StatusCompleted || a.Version != r.BaseVersion || a.InventoryDigest != r.BaseDigest {
		return nil, persistence.ErrConflict
	}
	a.UpdateRequest = r
	a.Status = enums.StatusQueued
	a.ExpectedDigest = ""
	return a, nil
}

func TestUpdateUploadPassesAllInputsToOneWorkflow(t *testing.T) {
	for _, kind := range []ocfl.ChangeKind{ocfl.AddObject, ocfl.AddMetadata, ocfl.EditMetadata, ocfl.ModifyObject} {
		t.Run(string(kind), func(t *testing.T) {
			s, b, p, w, _ := setupUpload()
			s.Logger = logr.Discard()
			bucket := memblob.OpenBucket(nil)
			defer bucket.Close()
			s.Storage, _ = storage.New(bucket, "app/")
			s.OCFL = ocflgo.Engine{}
			files, digest := testfixture.TwoVersions()
			for name, data := range files {
				if err := bucket.WriteAll(t.Context(), "app/ocfl/object/"+name, data, nil); err != nil {
					t.Fatal(err)
				}
			}
			id := uuid.MustParse("52ae77ad-9ac9-4450-a28d-d6044d01f7f0")
			p.rows[id] = &persistence.InformationPackage{
				UUID:            id,
				Name:            "original.zip",
				SourceSize:      123,
				Status:          enums.StatusCompleted,
				Version:         "v2",
				InventoryDigest: digest,
				ObjectID:        testfixture.ObjectID,
				ObjectPath:      "object",
			}
			if kind.Addition() {
				for _, target := range []string{"../..", "new/../../outside", "/absolute", "new//nested", `new\nested`, "changed.txt/nested"} {
					content, body := uploadBody(t, []string{"new.bin"}, []byte("rejected"))
					_, err := s.Update(t.Context(), &api.UpdatePayload{
						UUID:        id.String(),
						Kind:        string(kind),
						Path:        target,
						Version:     "v2",
						ContentType: content.ContentType,
					}, body)
					if err == nil || len(b.data) != 0 || p.rows[id].Status != enums.StatusCompleted ||
						w.request.Update != nil {
						t.Fatalf("unsafe directory %q accepted or changed state: %v", target, err)
					}
				}
			}
			names, target := []string{"new.unknown"}, "new/nested"
			if !kind.Addition() {
				names, target = []string{"changed.txt"}, "changed.txt"
			}
			content, body := uploadBody(t, names, []byte("new data"))
			res, err := s.Update(
				t.Context(),
				&api.UpdatePayload{
					UUID:        id.String(),
					Kind:        string(kind),
					Path:        target,
					Version:     "v2",
					ContentType: content.ContentType,
				},
				body,
			)
			if err != nil {
				t.Fatal(err)
			}
			r := w.request.Update
			if res.UUID != id.String() || r == nil || r.Change.Kind != kind || r.Change.Path != target ||
				r.BaseDigest != digest ||
				r.BaseVersion != "v2" ||
				len(r.Files) != len(names) {
				t.Fatalf("lost update inputs: %+v", r)
			}
			if len(b.data) != len(names) || len(p.rows) != 1 || p.rows[id].Name != "original.zip" ||
				p.rows[id].SourceSize != 123 {
				t.Fatal("update changed original identity or lost uploads")
			}
			for _, f := range r.Files {
				if string(b.data[f.Key]) != "new data" || f.Size != 8 || len(f.SHA256) != 64 {
					t.Fatalf("bad source evidence: %+v", f)
				}
			}
			if w.request.WorkflowID() == "create-ocfl-"+id.String() {
				t.Fatal("update reused creation workflow")
			}
		})
	}
}
