// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package activities

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"gocloud.dev/blob/memblob"

	api "github.com/jraddaoui/provenant/internal/api/gen/information_packages"
	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/event"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/ocfl/ocflgo"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/storage"
	"github.com/jraddaoui/provenant/internal/testfixture"
)

type updatePersistence struct {
	persistence.Service
	item *persistence.InformationPackage
}

func (s *updatePersistence) LockedUpdate(
	_ context.Context,
	id, updateID uuid.UUID,
	fn func(*persistence.InformationPackage) error,
) (*persistence.InformationPackage, error) {
	if s.item.UUID != id || s.item.UpdateRequest.ID != updateID {
		return nil, persistence.ErrConflict
	}
	copy := *s.item
	if err := fn(&copy); err != nil {
		return nil, err
	}
	*s.item = copy
	return s.item, nil
}

type updateEvents struct {
	event.Service[*api.InformationPackageEvent]
	count int
}

func (e *updateEvents) PublishEvent(context.Context, *api.InformationPackageEvent) { e.count++ }

func TestUnchangedUpdateCompletesWithoutPublishingOrChangingDates(t *testing.T) {
	for _, kind := range []ocfl.ChangeKind{ocfl.EditMetadata, ocfl.ModifyObject} {
		t.Run(string(kind), func(t *testing.T) {
			bucket := memblob.OpenBucket(nil)
			t.Cleanup(func() { _ = bucket.Close() })
			store, err := storage.New(bucket, "app/")
			if err != nil {
				t.Fatal(err)
			}
			files, digest := testfixture.TwoVersions()
			for name, data := range files {
				if err := bucket.WriteAll(t.Context(), "app/ocfl/object/"+name, data, nil); err != nil {
					t.Fatal(err)
				}
			}
			previousDate := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
			item := &persistence.InformationPackage{
				UUID:            uuid.New(),
				Status:          enums.StatusProcessing,
				ObjectID:        testfixture.ObjectID,
				ObjectPath:      "object",
				InventoryDigest: digest,
				Version:         "v2",
				CreatedAt:       previousDate,
				UpdatedAt:       previousDate,
				UpdateRequest: &persistence.ObjectUpdate{
					ID: uuid.New(), BaseVersion: "v2", BaseDigest: digest,
					CreatedAt: previousDate.Add(time.Hour), Change: ocfl.Change{Kind: kind},
				},
			}
			events := &updateEvents{}
			activity := Activities{
				Persistence: &updatePersistence{item: item},
				Storage:     store,
				Updates:     ocflgo.Engine{},
				Events:      events,
			}
			params := ObjectParams{UUID: item.UUID, UpdateID: item.UpdateRequest.ID, Object: ocfl.Created{
				ID: item.ObjectID, ObjectPath: item.ObjectPath, Version: "v2", InventoryDigest: digest,
				// No local directory: unchanged completion must not publish files.
			}}
			if err := activity.Expect(t.Context(), params); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := activity.Publish(t.Context(), params); err != nil {
					t.Fatal(err)
				}
				if item.Status != enums.StatusCompleted || item.Version != "v2" || item.InventoryDigest != digest ||
					!item.CreatedAt.Equal(previousDate) || !item.UpdatedAt.Equal(previousDate) {
					t.Fatalf("unchanged completion altered the version or dates: %+v", item)
				}
			}
			object, err := store.Object("object")
			if err != nil {
				t.Fatal(err)
			}
			names, err := object.List(t.Context())
			if err != nil || len(names) != len(files) {
				t.Fatal("unchanged completion published files", err)
			}
			if events.count != 2 {
				t.Fatal("completion did not notify the view")
			}
			item.UpdateRequest.ID = uuid.New()
			if err := activity.Publish(t.Context(), params); err == nil {
				t.Fatal("stale completion passed the update fence")
			}
		})
	}
}
