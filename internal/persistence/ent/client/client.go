// SPDX-FileCopyrightText: Artefactual Systems Inc. and Enduro contributors
// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/persistence/ent/db"
	"github.com/jraddaoui/provenant/internal/persistence/ent/db/informationpackage"
)

type client struct{ ent *db.Client }

func New(conn *sql.DB) persistence.Service {
	return &client{ent: db.NewClient(db.Driver(entsql.OpenDB(dialect.MySQL, conn)))}
}

func dbError(err error) error {
	switch {
	case err == nil:
		return nil
	case db.IsNotFound(err):
		return fmt.Errorf("%w: %v", persistence.ErrNotFound, err)
	case db.IsConstraintError(err), db.IsValidationError(err):
		return fmt.Errorf("%w: %v", persistence.ErrNotValid, err)
	default:
		return err
	}
}

func convert(a *db.InformationPackage) *persistence.InformationPackage {
	return &persistence.InformationPackage{
		UUID:            a.UUID,
		Name:            a.Name,
		Status:          a.Status,
		CreatedAt:       a.CreatedAt.UTC(),
		UpdatedAt:       a.UpdatedAt.UTC(),
		SourceKey:       a.SourceKey,
		SourceSize:      a.SourceSize,
		SourceSHA256:    a.SourceSha256,
		ObjectID:        a.ObjectID,
		ObjectPath:      a.ObjectPath,
		ExpectedDigest:  a.ExpectedDigest,
		InventoryDigest: a.InventoryDigest,
		Version:         a.Version,
		Failure:         a.Failure,
		CleanupWarning:  a.CleanupWarning,
		UpdateRequest:   a.UpdateRequest,
	}
}

func (c *client) Create(ctx context.Context, a *persistence.InformationPackage) error {
	if a.UUID == uuid.Nil || a.Name == "" {
		return persistence.ErrNotValid
	}
	now := time.Now().UTC().Truncate(time.Second)
	row, err := c.ent.InformationPackage.Create().SetUUID(a.UUID).SetName(a.Name).
		SetSourceKey(a.SourceKey).
		SetSourceSize(a.SourceSize).SetSourceSha256(a.SourceSHA256).SetObjectID("urn:uuid:" + a.UUID.String()).
		SetStatus(enums.StatusQueued).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return dbError(err)
	}
	*a = *convert(row)
	return nil
}

func (c *client) Read(ctx context.Context, id uuid.UUID) (*persistence.InformationPackage, error) {
	a, err := c.ent.InformationPackage.Query().Where(informationpackage.UUID(id)).Only(ctx)
	if err != nil {
		return nil, dbError(err)
	}
	return convert(a), nil
}

func (c *client) List(
	ctx context.Context,
	limit, offset int,
) ([]*persistence.InformationPackage, *persistence.PageResult, error) {
	limit, offset = persistence.Page(limit, offset)
	tx, err := c.ent.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }() // Read-only transaction; safe after commit.
	total, err := tx.InformationPackage.Query().Count(ctx)
	if err != nil {
		return nil, nil, err
	}
	rows, err := tx.InformationPackage.Query().
		Order(db.Desc(informationpackage.FieldID)).
		Limit(limit).
		Offset(offset).
		All(ctx)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	items := make([]*persistence.InformationPackage, 0, len(rows))
	for _, row := range rows {
		items = append(items, convert(row))
	}
	return items, &persistence.PageResult{Limit: limit, Offset: offset, Total: total}, nil
}

func (c *client) Update(
	ctx context.Context,
	id uuid.UUID,
	status enums.Status,
	failure string,
) (*persistence.InformationPackage, error) {
	if status != enums.StatusProcessing && status != enums.StatusError && status != enums.StatusCanceled {
		return nil, persistence.ErrNotValid
	}
	_, err := c.ent.InformationPackage.Update().
		Where(informationpackage.UUID(id), informationpackage.UpdateIDEQ(""), informationpackage.StatusIn(enums.StatusQueued, enums.StatusProcessing)).
		SetStatus(status).
		SetFailure(bounded(failure)).
		Save(ctx)
	if err != nil {
		return nil, dbError(err)
	}
	return c.Read(ctx, id)
}

func bounded(s string) string {
	r := []rune(s)
	if len(r) > 1024 {
		return string(r[:1024])
	}
	return s
}

func (c *client) Expect(ctx context.Context, id uuid.UUID, digest, path string) error {
	if len(digest) != 128 || path == "" {
		return persistence.ErrNotValid
	}
	_, err := c.ent.InformationPackage.Update().
		Where(informationpackage.UUID(id), informationpackage.UpdateIDEQ(""), informationpackage.ExpectedDigestEQ(""), informationpackage.StatusIn(enums.StatusQueued, enums.StatusProcessing)).
		SetExpectedDigest(digest).
		SetObjectPath(path).
		Save(ctx)
	if err != nil {
		return dbError(err)
	}
	a, err := c.Read(ctx, id)
	if err != nil {
		return err
	}
	if a.ExpectedDigest != digest || a.ObjectPath != path {
		return persistence.ErrConflict
	}
	return nil
}

func (c *client) Finalize(ctx context.Context, id uuid.UUID, digest string) (*persistence.InformationPackage, error) {
	if len(digest) != 128 {
		return nil, persistence.ErrNotValid
	}
	_, err := c.ent.InformationPackage.Update().
		Where(informationpackage.UUID(id), informationpackage.UpdateIDEQ(""), informationpackage.ExpectedDigestEQ(digest), informationpackage.ObjectPathNEQ(""), informationpackage.StatusIn(enums.StatusQueued, enums.StatusProcessing)).
		SetInventoryDigest(digest).
		SetVersion("v1").
		SetStatus(enums.StatusCompleted).
		SetFailure("").
		Save(ctx)
	if err != nil {
		return nil, dbError(err)
	}
	a, err := c.Read(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.Status != enums.StatusCompleted || a.InventoryDigest != digest {
		return nil, persistence.ErrConflict
	}
	return a, nil
}

func (c *client) Cleanup(ctx context.Context, id uuid.UUID, warning string) error {
	_, err := c.ent.InformationPackage.Update().
		Where(informationpackage.UUID(id)).
		SetCleanupWarning(bounded(warning)).
		Save(ctx)
	return dbError(err)
}

func (c *client) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := c.ent.InformationPackage.Delete().Where(informationpackage.UUID(id)).Exec(ctx)
	return dbError(err)
}

func (c *client) Active(ctx context.Context, limit, offset int) ([]*persistence.InformationPackage, error) {
	rows, err := c.ent.InformationPackage.Query().
		Where(informationpackage.StatusIn(enums.StatusQueued, enums.StatusProcessing)).
		Order(db.Asc(informationpackage.FieldID)).
		Limit(limit).
		Offset(offset).
		All(ctx)
	if err != nil {
		return nil, dbError(err)
	}
	items := make([]*persistence.InformationPackage, 0, len(rows))
	for _, row := range rows {
		items = append(items, convert(row))
	}
	return items, nil
}
