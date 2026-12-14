// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
package informationpackage

import (
	"context"
	"crypto/sha512"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gocloud.dev/blob/memblob"

	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/ocfl/ocflgo"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/storage"
	"github.com/jraddaoui/provenant/internal/testfixture"
)

type recoveryPersistence struct {
	persistence.Service
	item      *persistence.InformationPackage
	fail      bool
	finalized int
}

func (p *recoveryPersistence) LockedUpdate(
	_ context.Context,
	_, updateID uuid.UUID,
	fn func(*persistence.InformationPackage) error,
) (*persistence.InformationPackage, error) {
	if p.fail {
		return nil, errors.New("database unavailable")
	}
	if p.item.UpdateRequest == nil || p.item.UpdateRequest.ID != updateID {
		return nil, persistence.ErrConflict
	}
	copy := *p.item
	if err := fn(&copy); err != nil {
		return nil, err
	}
	*p.item = copy
	return p.item, nil
}

func TestReconcileUpdateRequiresCompleteExpectedHistory(t *testing.T) {
	for _, scenario := range []string{"complete", "missing content", "changed base", "database failure", "canceled", "unchanged", "unchanged missing content", "unchanged addition"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			b := memblob.OpenBucket(nil)
			defer b.Close()
			store, _ := storage.New(b, "app/")
			files, digest := testfixture.TwoVersions()
			base := fmt.Sprintf("%x", sha512.Sum512(files["v1/inventory.json"]))
			for name, data := range files {
				if err := b.WriteAll(ctx, "app/ocfl/object/"+name, data, nil); err != nil {
					t.Fatal(err)
				}
			}
			row := &persistence.InformationPackage{
				UUID:            uuid.New(),
				Status:          enums.StatusProcessing,
				ObjectID:        testfixture.ObjectID,
				ObjectPath:      "object",
				ExpectedDigest:  digest,
				InventoryDigest: base,
				Version:         "v1",
				UpdateRequest:   &persistence.ObjectUpdate{ID: uuid.New(), BaseVersion: "v1", BaseDigest: base},
			}
			previousDate := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
			if strings.HasPrefix(scenario, "unchanged") {
				row.Version, row.InventoryDigest = "v2", digest
				row.UpdateRequest.BaseVersion, row.UpdateRequest.BaseDigest = "v2", digest
				row.UpdateRequest.Change.Kind = ocfl.EditMetadata
				if scenario == "unchanged addition" {
					row.UpdateRequest.Change.Kind = ocfl.AddMetadata
				}
			}
			originalVersion := row.Version
			row.CreatedAt, row.UpdatedAt = previousDate, previousDate
			row.UpdateRequest.CreatedAt = previousDate.Add(time.Hour)
			p := &recoveryPersistence{item: row, fail: scenario == "database failure"}
			state := ExecutionFailed
			if scenario == "canceled" {
				state = ExecutionCanceled
			}
			if scenario == "missing content" || scenario == "unchanged missing content" {
				obj, err := (ocflgo.Engine{}).Read(ctx, mustObject(t, store), digest, testfixture.ObjectID)
				if err != nil {
					t.Fatal(err)
				}
				for name := range obj.Manifest() {
					if err := b.Delete(ctx, "app/ocfl/object/"+name); err != nil {
						t.Fatal(err)
					}
					break
				}
			}
			if scenario == "changed base" {
				row.UpdateRequest.BaseDigest = fmt.Sprintf("%0128d", 0)
			}
			s := Service{
				Persistence: p,
				Storage:     store,
				OCFL:        ocflgo.Engine{},
				Workflows:   &testWorkflows{state: state},
				Events:      &testEvents{},
			}
			err := s.Reconcile(ctx)
			if scenario == "complete" {
				if err != nil || row.Status != enums.StatusCompleted || row.Version != "v2" ||
					row.InventoryDigest != digest || !row.UpdatedAt.Equal(row.UpdateRequest.CreatedAt) {
					t.Fatalf("did not finalize expected update: %+v %v", row, err)
				}
			} else if scenario == "unchanged" {
				if err != nil || row.Status != enums.StatusCompleted || row.Version != "v2" ||
					row.InventoryDigest != digest {
					t.Fatalf("did not recover unchanged update: %+v %v", row, err)
				}
			} else if scenario == "canceled" {
				if err != nil || row.Status != enums.StatusCanceled {
					t.Fatal("canceled update reported completed", err)
				}
			} else if err == nil || row.Status != enums.StatusProcessing || row.Version != originalVersion {
				t.Fatal("unverified update finalized", err)
			}
			if !row.CreatedAt.Equal(previousDate) || (scenario != "complete" && !row.UpdatedAt.Equal(previousDate)) {
				t.Fatal("recovery changed the creation date or dated an unsuccessful update")
			}
		})
	}
}

func mustObject(t *testing.T, s *storage.Storage) *storage.Object {
	t.Helper()
	object, err := s.Object("object")
	if err != nil {
		t.Fatal(err)
	}
	return object
}

func (p *recoveryPersistence) Active(context.Context, int, int) ([]*persistence.InformationPackage, error) {
	if p.item.Status != enums.StatusProcessing {
		return nil, nil
	}
	return []*persistence.InformationPackage{p.item}, nil
}

func (p *recoveryPersistence) Read(context.Context, uuid.UUID) (*persistence.InformationPackage, error) {
	return p.item, nil
}

func (p *recoveryPersistence) Finalize(
	_ context.Context,
	_ uuid.UUID,
	digest string,
) (*persistence.InformationPackage, error) {
	if p.fail {
		return nil, errors.New("database unavailable")
	}
	if digest != p.item.ExpectedDigest {
		return nil, persistence.ErrConflict
	}
	p.item.Status = enums.StatusCompleted
	p.item.InventoryDigest = digest
	p.item.Version = "v1"
	p.finalized++
	return p.item, nil
}

func TestReconcileSamePublishedObjectAfterTerminalDatabaseFailure(t *testing.T) {
	ctx := t.Context()
	b := memblob.OpenBucket(nil)
	defer b.Close()
	store, _ := storage.New(b, "app/")
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "file"), []byte("original"), 0o600)
	id := uuid.New()
	objectID := "urn:uuid:" + id.String()
	engine := ocflgo.Engine{}
	obj, err := engine.Create(
		ctx,
		ocfl.CreateRequest{
			Source:    src,
			Workspace: t.TempDir(),
			ID:        objectID,
			Created:   time.Now().UTC().Truncate(time.Second),
			Agent:     "Provenant",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Publish(ctx, obj); err != nil {
		t.Fatal(err)
	}
	row := &persistence.InformationPackage{
		UUID:           id,
		Status:         enums.StatusProcessing,
		ObjectID:       objectID,
		ObjectPath:     obj.ObjectPath,
		ExpectedDigest: obj.InventoryDigest,
	}
	p := &recoveryPersistence{item: row, fail: true}
	svc := Service{
		Persistence: p,
		Storage:     store,
		OCFL:        engine,
		Workflows:   &testWorkflows{state: ExecutionFailed},
		Events:      &testEvents{},
	}
	if err = svc.Reconcile(ctx); err == nil {
		t.Fatal("database failure hidden")
	}
	if row.Status != enums.StatusProcessing {
		t.Fatal("lost recovery eligibility")
	}
	p.fail = false
	if err = svc.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if p.finalized != 1 || row.Version != "v1" || row.ObjectPath != obj.ObjectPath {
		t.Fatal("created another logical object")
	}
	if err = svc.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if p.finalized != 1 {
		t.Fatal("reconciled twice")
	}
	row.Status = enums.StatusProcessing
	b.Delete(ctx, "app/ocfl/"+obj.ObjectPath+"/v1/inventory.json")
	if err = svc.Reconcile(ctx); err == nil {
		t.Fatal("incomplete object passed recovery")
	}
	if row.Status == enums.StatusCompleted {
		t.Fatal("missing evidence marked completed")
	}
}
