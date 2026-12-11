// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package informationpackage

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jraddaoui/provenant/internal/persistence"
)

var ErrStartRejected = errors.New("workflow start definitely rejected")

type ExecutionState string

const (
	ExecutionAbsent    ExecutionState = "absent"
	ExecutionRunning   ExecutionState = "running"
	ExecutionCompleted ExecutionState = "completed"
	ExecutionFailed    ExecutionState = "failed"
	ExecutionCanceled  ExecutionState = "canceled"
)

type CreateRequest struct {
	UUID                                    uuid.UUID
	Name, SourceKey, SourceSHA256, ObjectID string
	SourceSize                              int64
	CreatedAt                               time.Time
	ObjectPath                              string
	Update                                  *persistence.ObjectUpdate
}

func (r CreateRequest) WorkflowID() string {
	if r.Update != nil {
		return "update-ocfl-" + r.UUID.String() + "-" + r.Update.ID.String()
	}
	return "create-ocfl-" + r.UUID.String()
}

func Request(a *persistence.InformationPackage) CreateRequest {
	return CreateRequest{
		UUID:         a.UUID,
		Name:         a.Name,
		SourceKey:    a.SourceKey,
		SourceSHA256: a.SourceSHA256,
		SourceSize:   a.SourceSize,
		ObjectID:     a.ObjectID,
		CreatedAt:    a.CreatedAt,
		ObjectPath:   a.ObjectPath,
		Update:       a.UpdateRequest,
	}
}

type WorkflowClient interface {
	Start(context.Context, CreateRequest) error
	Inspect(context.Context, string) (ExecutionState, error)
}
