// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"

	"github.com/google/uuid"

	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/persistence/ent/db/informationpackage"
)

func (c *client) ReserveUpdate(
	ctx context.Context,
	id uuid.UUID,
	r *persistence.ObjectUpdate,
) (*persistence.InformationPackage, error) {
	if r == nil || r.ID == uuid.Nil || len(r.BaseDigest) != 128 || r.CreatedAt.IsZero() {
		return nil, persistence.ErrNotValid
	}
	if _, err := ocfl.NextVersion(r.BaseVersion); err != nil {
		return nil, persistence.ErrNotValid
	}
	n, err := c.ent.InformationPackage.Update().
		Where(informationpackage.UUID(id), informationpackage.StatusEQ(enums.StatusCompleted), informationpackage.InventoryDigestEQ(r.BaseDigest), informationpackage.VersionEQ(r.BaseVersion)).
		SetStatus(enums.StatusQueued).
		SetUpdateID(r.ID.String()).
		SetUpdateRequest(r).
		SetExpectedDigest("").
		SetFailure("").
		SetCleanupWarning("").
		Save(ctx)
	if err != nil {
		return nil, dbError(err)
	}
	if n != 1 {
		return nil, persistence.ErrConflict
	}
	return c.Read(ctx, id)
}

// LockedUpdate fences every update mutation, including storage publication, by
// the persisted operation ID. The no-op UPDATE acquires an InnoDB row lock before
// the read; delayed attempts cannot publish after a later update has reserved it.
func (c *client) LockedUpdate(
	ctx context.Context,
	id, updateID uuid.UUID,
	fn func(*persistence.InformationPackage) error,
) (*persistence.InformationPackage, error) {
	if updateID == uuid.Nil {
		return nil, persistence.ErrNotValid
	}
	tx, err := c.ent.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.InformationPackage.Update().
		Where(informationpackage.UUID(id), informationpackage.UpdateIDEQ(updateID.String())).
		SetUpdateID(updateID.String()).
		Save(ctx)
	if err != nil {
		return nil, dbError(err)
	}
	row, err := tx.InformationPackage.Query().Where(informationpackage.UUID(id)).Only(ctx)
	if err != nil {
		return nil, dbError(err)
	}
	if row.UpdateID != updateID.String() || row.UpdateRequest == nil || row.UpdateRequest.ID != updateID {
		return nil, persistence.ErrConflict
	}
	a := convert(row)
	if err := fn(a); err != nil {
		return nil, err
	}
	_, err = tx.InformationPackage.UpdateOneID(row.ID).
		SetStatus(a.Status).
		SetExpectedDigest(a.ExpectedDigest).
		SetInventoryDigest(a.InventoryDigest).
		SetVersion(a.Version).
		SetUpdatedAt(a.UpdatedAt).
		SetFailure(bounded(a.Failure)).
		SetCleanupWarning(bounded(a.CleanupWarning)).
		Save(ctx)
	if err != nil {
		return nil, dbError(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return a, nil
}
