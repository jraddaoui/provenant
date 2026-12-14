// SPDX-FileCopyrightText: Artefactual Systems Inc. and Enduro contributors
// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package informationpackage

import (
	"context"
	"errors"
	"time"

	"github.com/go-logr/logr"
	"github.com/google/uuid"

	api "github.com/jraddaoui/provenant/internal/api/gen/information_packages"
	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/event"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/storage"
)

type Service struct {
	Persistence persistence.Service
	Source      Store
	Storage     *storage.Storage
	OCFL        ocfl.Reader
	Workflows   WorkflowClient
	Events      event.Service[*api.InformationPackageEvent]
	Logger      logr.Logger
}

var _ api.Service = (*Service)(nil)

func Public(a *persistence.InformationPackage) *api.ProvenantInformationPackage {
	item := &api.ProvenantInformationPackage{
		UUID:   a.UUID.String(),
		Name:   a.Name,
		Status: string(a.Status),
		CreatedAt: a.CreatedAt.UTC().
			Format(time.RFC3339),
		UpdatedAt:      a.UpdatedAt.UTC().Format(time.RFC3339),
		SourceSize:     a.SourceSize,
		ObjectID:       &a.ObjectID,
		Version:        &a.Version,
		Failure:        &a.Failure,
		CleanupWarning: &a.CleanupWarning,
	}
	if a.UpdateRequest != nil {
		kind := string(a.UpdateRequest.Change.Kind)
		item.UpdateKind = &kind
		unchanged := a.Status == enums.StatusCompleted && a.ExpectedDigest == a.InventoryDigest &&
			a.UpdateRequest.Unchanged(a.Version, a.InventoryDigest)
		item.UpdateUnchanged = &unchanged
	}
	return item
}

func SourceKey(id uuid.UUID, name string) string { return id.String() + "/" + name }

func (s *Service) internalError(action string, err error) error {
	s.Logger.Error(err, action)
	return api.MakeInternalError(errors.New(action))
}

func (s *Service) read(ctx context.Context, text string) (*persistence.InformationPackage, error) {
	id, err := uuid.Parse(text)
	if err != nil {
		return nil, api.MakeNotValid(errors.New("invalid UUID"))
	}
	a, err := s.Persistence.Read(ctx, id)
	if errors.Is(err, persistence.ErrNotFound) {
		return nil, api.MakeNotFound(errors.New("information package not found"))
	}
	if err != nil {
		return nil, s.internalError("read information package", err)
	}
	return a, nil
}

func (s *Service) List(ctx context.Context, p *api.ListPayload) (*api.ListResult, error) {
	limit, offset := 0, 0
	if p.Limit != nil {
		limit = *p.Limit
	}
	if p.Offset != nil {
		offset = *p.Offset
	}
	rows, page, err := s.Persistence.List(ctx, limit, offset)
	if err != nil {
		return nil, s.internalError("list information packages", err)
	}
	items := make(api.ProvenantInformationPackageCollection, 0, len(rows))
	for _, a := range rows {
		items = append(items, Public(a))
	}
	return &api.ListResult{
		Items: items,
		Page:  &api.ProvenantPage{Limit: page.Limit, Offset: page.Offset, Total: page.Total},
	}, nil
}

func (s *Service) Show(ctx context.Context, p *api.ShowPayload) (*api.ProvenantInformationPackage, error) {
	a, err := s.read(ctx, p.UUID)
	if err != nil {
		return nil, err
	}
	return Public(a), nil
}

func (s *Service) PublishCreated(ctx context.Context, a *persistence.InformationPackage) {
	s.Events.PublishEvent(
		ctx,
		&api.InformationPackageEvent{
			Value: api.NewValueInformationPackageCreatedEvent(
				&api.InformationPackageCreatedEvent{UUID: a.UUID.String(), Item: Public(a)},
			),
		},
	)
}

func PublishUpdated(
	ctx context.Context,
	events event.Service[*api.InformationPackageEvent],
	a *persistence.InformationPackage,
) {
	events.PublishEvent(
		ctx,
		&api.InformationPackageEvent{
			Value: api.NewValueInformationPackageUpdatedEvent(
				&api.InformationPackageUpdatedEvent{UUID: a.UUID.String(), Item: Public(a)},
			),
		},
	)
}
