// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package informationpackage

import (
	"context"
	"errors"
	"time"

	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/storage"
)

func (s *Service) reconcileUpdate(
	ctx context.Context,
	r CreateRequest,
	state ExecutionState,
	status enums.Status,
) error {
	if state == ExecutionRunning {
		return nil
	}
	if state == ExecutionAbsent && status == enums.StatusQueued {
		c, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		err := s.Workflows.Start(c, r)
		if !errors.Is(err, ErrStartRejected) {
			return err
		}
	}
	item, err := s.Persistence.LockedUpdate(ctx, r.UUID, r.Update.ID, func(a *persistence.InformationPackage) error {
		if a.Status == enums.StatusCompleted {
			return nil
		}
		if a.Status != enums.StatusQueued && a.Status != enums.StatusProcessing {
			return nil
		}
		if state == ExecutionCanceled {
			a.Status = enums.StatusCanceled
			a.Failure = "Update workflow was canceled."
			return nil
		}
		if a.ExpectedDigest != "" {
			// Publication can outlive a failed workflow. Preserve this fence unless
			// the exact expected object has been verified after execution stopped.
			if err := s.verifyUpdated(ctx, a); err != nil {
				return err
			}
			next, err := ocfl.NextVersion(a.UpdateRequest.BaseVersion)
			if err != nil {
				return err
			}
			if a.UpdateRequest.Unchanged(a.Version, a.ExpectedDigest) {
				next = a.UpdateRequest.BaseVersion
			} else {
				a.UpdatedAt = a.UpdateRequest.CreatedAt
			}
			a.InventoryDigest = a.ExpectedDigest
			a.Version = next
			a.Status = enums.StatusCompleted
			a.Failure = ""
			return nil
		}
		a.Status = enums.StatusError
		a.Failure = "Update workflow stopped before publication."
		return nil
	})
	if err != nil {
		return err
	}
	PublishUpdated(ctx, s.Events, item)
	return nil
}

func (s *Service) verifyUpdated(ctx context.Context, a *persistence.InformationPackage) error {
	src, err := s.Storage.Object(a.ObjectPath)
	if err != nil {
		return err
	}
	obj, err := s.OCFL.Read(ctx, src, a.ExpectedDigest, a.ObjectID)
	if err != nil {
		return err
	}
	next, err := ocfl.NextVersion(a.UpdateRequest.BaseVersion)
	if a.UpdateRequest.Unchanged(a.Version, a.ExpectedDigest) && a.InventoryDigest == a.UpdateRequest.BaseDigest {
		next = a.UpdateRequest.BaseVersion
	}
	if err != nil || obj.Versions()[0].ID != next {
		return ocfl.ErrConflict
	}
	digest, err := storage.FileHash(ctx, src, a.UpdateRequest.BaseVersion+"/inventory.json")
	if err != nil {
		return err
	}
	if digest != a.UpdateRequest.BaseDigest {
		return ocfl.ErrConflict
	}
	expected := obj.Manifest()
	// Application-created objects contain declaration, inventories and content.
	// Unknown extra keys require operator inspection, never automatic completion.
	controls := []string{"0=ocfl_object_1.1", "inventory.json", "inventory.json.sha512"}
	for _, v := range obj.Versions() {
		controls = append(controls, v.ID+"/inventory.json", v.ID+"/inventory.json.sha512")
	}
	for _, name := range controls {
		dig, err := storage.FileHash(ctx, src, name)
		if err != nil {
			return err
		}
		expected[name] = dig
	}
	expected["inventory.json"] = a.ExpectedDigest
	expected[next+"/inventory.json"] = a.ExpectedDigest
	return src.Check(ctx, expected)
}
