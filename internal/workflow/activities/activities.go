// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package activities

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	temporalsdk_activity "go.temporal.io/sdk/activity"
	temporalsdk_temporal "go.temporal.io/sdk/temporal"

	api "github.com/jraddaoui/provenant/internal/api/gen/information_packages"
	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/event"
	"github.com/jraddaoui/provenant/internal/informationpackage"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/storage"
)

const (
	CreateWorkspaceName = "create-workspace"
	ExtractName         = "extract-information-package"
	CreateObjectName    = "create-ocfl-object"
	PublishName         = "publish-ocfl-object"
	ExpectName          = "record-expected-object"
	FinalizeName        = "finalize-information-package"
	UpdateStatusName    = "update-information-package-status"
	CleanupWarningName  = "record-cleanup-warning"
	PrepareUpdateName   = "prepare-ocfl-update"
)

type (
	Activities struct {
		ScratchDir  string
		Persistence persistence.Service
		Events      event.Service[*api.InformationPackageEvent]
		Storage     *storage.Storage
		OCFL        ocfl.Creator
		Updates     interface {
			ocfl.Reader
			ocfl.Updater
		}
	}
	WorkspaceParams struct {
		UUID    uuid.UUID
		Attempt int
	}
	LocalParams struct {
		Workspace, Source, Directory string
		Request                      informationpackage.CreateRequest
	}
	ObjectParams struct {
		UUID     uuid.UUID
		Object   ocfl.Created
		UpdateID uuid.UUID
	}
	StatusParams struct {
		UUID     uuid.UUID
		Status   enums.Status
		Failure  string
		UpdateID uuid.UUID
	}
)

func heartbeat(ctx context.Context) func() {
	if !temporalsdk_activity.IsActivity(ctx) {
		return func() {}
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				temporalsdk_activity.RecordHeartbeat(ctx)
			}
		}
	})
	return func() { close(stop); wg.Wait() }
}

func (a *Activities) CreateWorkspace(ctx context.Context, p WorkspaceParams) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p.UUID == uuid.Nil {
		return "", errors.New("missing UUID")
	}
	if err := os.MkdirAll(a.ScratchDir, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(a.ScratchDir, fmt.Sprintf("%s-%d-", p.UUID, p.Attempt))
}

func (a *Activities) UpdateStatus(ctx context.Context, p StatusParams) error {
	if p.UpdateID != uuid.Nil {
		return a.updateStatus(ctx, p)
	}
	item, err := a.Persistence.Update(ctx, p.UUID, p.Status, p.Failure)
	if err != nil {
		return err
	}
	informationpackage.PublishUpdated(ctx, a.Events, item)
	return nil
}

func (a *Activities) CleanupWarning(ctx context.Context, p StatusParams) error {
	if p.UpdateID != uuid.Nil {
		_, err := a.Persistence.LockedUpdate(
			ctx,
			p.UUID,
			p.UpdateID,
			func(item *persistence.InformationPackage) error { item.CleanupWarning = p.Failure; return nil },
		)
		return err
	}
	return a.Persistence.Cleanup(ctx, p.UUID, p.Failure)
}

func (a *Activities) Expect(ctx context.Context, p ObjectParams) error {
	if p.UpdateID != uuid.Nil {
		_, err := a.Persistence.LockedUpdate(ctx, p.UUID, p.UpdateID, func(item *persistence.InformationPackage) error {
			r := item.UpdateRequest
			next, err := ocfl.NextVersion(r.BaseVersion)
			if err != nil || (!r.Unchanged(p.Object.Version, p.Object.InventoryDigest) && p.Object.Version != next) ||
				item.ObjectID != p.Object.ID {
				return persistence.ErrConflict
			}
			if (item.Status != enums.StatusProcessing && item.Status != enums.StatusCompleted) ||
				(item.ExpectedDigest != "" && item.ExpectedDigest != p.Object.InventoryDigest) ||
				len(p.Object.InventoryDigest) != 128 ||
				item.ObjectPath != p.Object.ObjectPath {
				return persistence.ErrConflict
			}
			// The base digest records a verified no-change result for recovery.
			item.ExpectedDigest = p.Object.InventoryDigest
			return nil
		})
		return updateError(err)
	}
	err := a.Persistence.Expect(ctx, p.UUID, p.Object.InventoryDigest, p.Object.ObjectPath)
	if errors.Is(err, persistence.ErrConflict) {
		return temporalsdk_temporal.NewNonRetryableApplicationError(err.Error(), "object-conflict", err)
	}
	return err
}

func (a *Activities) Finalize(ctx context.Context, p ObjectParams) error {
	item, err := a.Persistence.Finalize(ctx, p.UUID, p.Object.InventoryDigest)
	if err != nil {
		return err
	}
	informationpackage.PublishUpdated(ctx, a.Events, item)
	return nil
}

func (a *Activities) Extract(ctx context.Context, p LocalParams) (string, error) {
	stop := heartbeat(ctx)
	defer stop()
	name := filepath.Join(p.Workspace, p.Request.Name)
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	size, err := io.Copy(h, f)
	err = errors.Join(err, f.Close())
	if err != nil {
		return "", err
	}
	if size != p.Request.SourceSize || fmt.Sprintf("%x", h.Sum(nil)) != p.Request.SourceSHA256 {
		return "", temporalsdk_temporal.NewNonRetryableApplicationError(
			"source archive digest mismatch",
			"source-conflict",
			nil,
		)
	}
	root, err := Extract(ctx, name, p.Workspace)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", temporalsdk_temporal.NewNonRetryableApplicationError(err.Error(), "invalid-archive", err)
	}
	return root, nil
}

func (a *Activities) CreateObject(ctx context.Context, p LocalParams) (ocfl.Created, error) {
	stop := heartbeat(ctx)
	defer stop()
	if r := p.Request.Update; r != nil {
		dir, err := os.MkdirTemp(p.Workspace, "version-")
		if err != nil {
			return ocfl.Created{}, err
		}
		if err := os.CopyFS(dir, os.DirFS(p.Directory)); err != nil {
			return ocfl.Created{}, err
		}
		return a.Updates.Update(
			ctx,
			ocfl.UpdateRequest{
				Directory:   dir,
				Source:      p.Source,
				ID:          p.Request.ObjectID,
				ObjectPath:  p.Request.ObjectPath,
				BaseVersion: r.BaseVersion,
				BaseDigest:  r.BaseDigest,
				Agent:       "Provenant",
				Created:     r.CreatedAt,
				Change:      r.Change,
			},
		)
	}
	return a.OCFL.Create(
		ctx,
		ocfl.CreateRequest{
			Source:    p.Source,
			Workspace: p.Workspace,
			ID:        p.Request.ObjectID,
			Created:   p.Request.CreatedAt,
			Agent:     "Provenant",
		},
	)
}

func (a *Activities) Publish(ctx context.Context, p ObjectParams) error {
	stop := heartbeat(ctx)
	defer stop()
	if p.UpdateID != uuid.Nil {
		return a.publishUpdate(ctx, p)
	}
	err := a.Storage.Publish(ctx, p.Object)
	if errors.Is(err, ocfl.ErrConflict) {
		return temporalsdk_temporal.NewNonRetryableApplicationError(err.Error(), "object-conflict", err)
	}
	return err
}
