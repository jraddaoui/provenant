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

	temporalsdk_temporal "go.temporal.io/sdk/temporal"

	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/informationpackage"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/persistence"
)

type PreparedUpdate struct{ Source, Directory string }

func updateError(err error) error {
	if errors.Is(err, persistence.ErrConflict) || errors.Is(err, ocfl.ErrConflict) {
		return temporalsdk_temporal.NewNonRetryableApplicationError(err.Error(), "update-conflict", err)
	}
	return err
}

func (a *Activities) PrepareUpdate(ctx context.Context, p LocalParams) (PreparedUpdate, error) {
	stop := heartbeat(ctx)
	defer stop()
	var result PreparedUpdate
	r := p.Request.Update
	if r == nil {
		return result, errors.New("missing update inputs")
	}
	// Activity retries also get fresh directories; partial local downloads are
	// never inputs to a later attempt.
	root, err := os.MkdirTemp(p.Workspace, "update-")
	if err != nil {
		return result, err
	}
	result = PreparedUpdate{Source: filepath.Join(root, "uploads"), Directory: filepath.Join(root, "object")}
	for _, dir := range []string{result.Source, result.Directory} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return result, err
		}
	}
	if err := a.Storage.DownloadBase(
		ctx,
		p.Request.ObjectPath,
		r.BaseVersion,
		r.BaseDigest,
		p.Request.ObjectID,
		result.Directory,
		a.Updates,
	); err != nil {
		return result, updateError(err)
	}
	for _, f := range r.Files {
		if !ocfl.ValidName(f.Name) || f.Key != informationpackage.SourceKey(r.ID, f.Name) {
			return result, updateError(ocfl.ErrConflict)
		}
		in, err := a.Storage.Bucket.NewReader(ctx, a.Storage.SourcePrefix()+f.Key, nil)
		if err != nil {
			return result, err
		}
		out, err := os.OpenFile(filepath.Join(result.Source, f.Name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			_ = in.Close()
			return result, err
		}
		h := sha256.New()
		size, copyErr := io.Copy(io.MultiWriter(out, h), in)
		if err := errors.Join(copyErr, out.Close(), in.Close()); err != nil {
			return result, err
		}
		if size != f.Size || fmt.Sprintf("%x", h.Sum(nil)) != f.SHA256 {
			return result, updateError(ocfl.ErrConflict)
		}
	}
	return result, nil
}

func (a *Activities) updateStatus(ctx context.Context, p StatusParams) error {
	item, err := a.Persistence.LockedUpdate(ctx, p.UUID, p.UpdateID, func(item *persistence.InformationPackage) error {
		if item.Status == enums.StatusCompleted {
			return nil
		}
		if item.Status != enums.StatusQueued && item.Status != enums.StatusProcessing {
			return persistence.ErrConflict
		}
		// Once publication may have begun, retain the pinned evidence for recovery.
		// An interrupted root switch must not become a completed or reusable object.
		if item.ExpectedDigest != "" && p.Status != enums.StatusProcessing {
			item.Failure = p.Failure
			return nil
		}
		item.Status = p.Status
		item.Failure = p.Failure
		return nil
	})
	if err != nil {
		return updateError(err)
	}
	informationpackage.PublishUpdated(ctx, a.Events, item)
	return nil
}

func (a *Activities) publishUpdate(ctx context.Context, p ObjectParams) error {
	item, err := a.Persistence.LockedUpdate(ctx, p.UUID, p.UpdateID, func(item *persistence.InformationPackage) error {
		r := item.UpdateRequest
		next, e := ocfl.NextVersion(r.BaseVersion)
		unchanged := r.Unchanged(p.Object.Version, p.Object.InventoryDigest)
		if unchanged {
			next = r.BaseVersion
		}
		if e != nil || next != p.Object.Version || item.ExpectedDigest != p.Object.InventoryDigest ||
			item.ObjectPath != p.Object.ObjectPath ||
			item.ObjectID != p.Object.ID {
			return persistence.ErrConflict
		}
		if item.Status == enums.StatusCompleted {
			if item.InventoryDigest != p.Object.InventoryDigest || item.Version != next {
				return persistence.ErrConflict
			}
			return nil
		}
		if item.Status != enums.StatusProcessing || item.Version != r.BaseVersion ||
			item.InventoryDigest != r.BaseDigest {
			return persistence.ErrConflict
		}
		if unchanged {
			// The session verified base and source bytes. Recheck the committed
			// reference under the operation lock; this path writes no OCFL files.
			src, err := a.Storage.Object(item.ObjectPath)
			if err != nil {
				return err
			}
			if _, err := a.Updates.Read(ctx, src, r.BaseDigest, item.ObjectID); err != nil {
				return err
			}
		} else {
			if err := a.Storage.PublishUpdate(ctx, p.Object, r.BaseVersion, r.BaseDigest); err != nil {
				return err
			}
			item.UpdatedAt = r.CreatedAt
		}
		item.InventoryDigest = p.Object.InventoryDigest
		item.Version = next
		item.Status = enums.StatusCompleted
		item.Failure = ""
		return nil
	})
	if err != nil {
		return updateError(err)
	}
	informationpackage.PublishUpdated(ctx, a.Events, item)
	return nil
}
