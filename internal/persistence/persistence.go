// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/ocfl"
)

var (
	ErrNotFound = errors.New("not found")
	ErrNotValid = errors.New("invalid data")
	ErrConflict = errors.New("conflicting reference")
)

type InformationPackage struct {
	UUID                                                                                    uuid.UUID
	Name                                                                                    string
	Status                                                                                  enums.Status
	CreatedAt                                                                               time.Time
	UpdatedAt                                                                               time.Time
	SourceKey                                                                               string
	SourceSize                                                                              int64
	SourceSHA256                                                                            string
	ObjectID, ObjectPath, ExpectedDigest, InventoryDigest, Version, Failure, CleanupWarning string
	UpdateRequest                                                                           *ObjectUpdate
}
type UpdateFile struct {
	Name, Key, SHA256 string
	Size              int64
}
type ObjectUpdate struct {
	ID                      uuid.UUID
	BaseVersion, BaseDigest string
	CreatedAt               time.Time
	Change                  ocfl.Change
	Files                   []UpdateFile
}

// Unchanged identifies a replacement result that retains the pinned base.
// Additions change logical state even when their bytes are already stored.
func (r *ObjectUpdate) Unchanged(version, digest string) bool {
	return (r.Change.Kind == ocfl.EditMetadata || r.Change.Kind == ocfl.ModifyObject) &&
		version == r.BaseVersion && len(digest) == 128 && digest == r.BaseDigest
}

type PageResult struct{ Limit, Offset, Total int }

//go:generate go tool mockgen -typed -destination=fake/mock_persistence.go -package=fake . Service
type Service interface {
	Create(context.Context, *InformationPackage) error
	Read(context.Context, uuid.UUID) (*InformationPackage, error)
	List(context.Context, int, int) ([]*InformationPackage, *PageResult, error)
	Active(context.Context, int, int) ([]*InformationPackage, error)
	Delete(context.Context, uuid.UUID) error
	Update(context.Context, uuid.UUID, enums.Status, string) (*InformationPackage, error)
	Expect(context.Context, uuid.UUID, string, string) error
	Finalize(context.Context, uuid.UUID, string) (*InformationPackage, error)
	Cleanup(context.Context, uuid.UUID, string) error
	ReserveUpdate(context.Context, uuid.UUID, *ObjectUpdate) (*InformationPackage, error)
	LockedUpdate(context.Context, uuid.UUID, uuid.UUID, func(*InformationPackage) error) (*InformationPackage, error)
}
