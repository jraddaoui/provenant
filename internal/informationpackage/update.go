// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package informationpackage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"time"

	"github.com/google/uuid"

	api "github.com/jraddaoui/provenant/internal/api/gen/information_packages"
	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/persistence"
)

func (s *Service) Update(ctx context.Context, p *api.UpdatePayload, req io.ReadCloser) (*api.UpdateResult, error) {
	defer req.Close()
	a, src, obj, err := s.ready(ctx, p.UUID)
	if err != nil {
		return nil, err
	}
	if p.Version != a.Version {
		return nil, api.MakeNotReady(
			errors.New("the current version changed; reload the information package before updating"),
		)
	}
	if _, err := ocfl.NextVersion(p.Version); err != nil {
		return nil, api.MakeNotValid(err)
	}
	files, err := s.objectFiles(ctx, src, obj, p.Version)
	if err != nil {
		return nil, err
	}
	media, params, err := mime.ParseMediaType(p.ContentType)
	if err != nil || media != "multipart/form-data" || params["boundary"] == "" {
		return nil, api.MakeNotValid(errors.New("expected multipart/form-data with boundary"))
	}
	updateID, err := uuid.NewRandom()
	if err != nil {
		return nil, s.internalError("generate update UUID", err)
	}
	r := &persistence.ObjectUpdate{
		ID:          updateID,
		BaseVersion: a.Version,
		BaseDigest:  a.InventoryDigest,
		CreatedAt:   time.Now().UTC().Truncate(time.Second),
		Change:      ocfl.Change{Kind: ocfl.ChangeKind(p.Kind), Path: p.Path},
	}
	keys := []string{}
	retain := false
	defer func() {
		if retain {
			return
		}
		for _, key := range keys {
			if err := cleanup(ctx, func(c context.Context) error { return s.Source.Delete(c, key) }); err != nil {
				s.Logger.Error(err, "Clean rejected update upload", "key", key)
			}
		}
	}()
	mr := multipart.NewReader(req, params["boundary"])
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, api.MakeNotValid(errors.New("invalid multipart framing"))
		}
		disposition, fields, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		name := fields["filename"]
		if err != nil || disposition != "form-data" || fields["name"] != "file" || !ocfl.ValidName(name) {
			return nil, api.MakeNotValid(errors.New("expected a file with an ordinary basename"))
		}
		r.Change.Names = append(r.Change.Names, name)
		if err := r.Change.Validate(files.files); err != nil {
			return nil, api.MakeNotValid(err)
		}
		key := SourceKey(updateID, name)
		keys = append(keys, key)
		wr, err := s.Source.NewWriter(ctx, key)
		if err != nil {
			return nil, s.internalError("open update upload", err)
		}
		h := sha256.New()
		size, copyErr := io.Copy(io.MultiWriter(wr, h), part)
		if err := errors.Join(copyErr, wr.Close()); err != nil {
			return nil, s.internalError("write update upload", err)
		}
		r.Files = append(
			r.Files,
			persistence.UpdateFile{Name: name, Key: key, Size: size, SHA256: fmt.Sprintf("%x", h.Sum(nil))},
		)
	}
	if err := r.Change.Validate(files.files); err != nil {
		return nil, api.MakeNotValid(err)
	}
	// Repeat the reference check after streaming, then reserve with a database CAS.
	if _, err := s.OCFL.Read(ctx, src, a.InventoryDigest, a.ObjectID); err != nil {
		return nil, api.MakeNotReady(errors.New("the information package changed during upload"))
	}
	reserveCtx, stop := context.WithTimeout(ctx, 10*time.Second)
	item, reserveErr := s.Persistence.ReserveUpdate(reserveCtx, a.UUID, r)
	stop()
	if reserveErr != nil {
		if errors.Is(reserveErr, persistence.ErrConflict) {
			return nil, api.MakeNotReady(errors.New("another update was accepted; reload the information package"))
		}
		var current *persistence.InformationPackage
		readErr := cleanup(
			ctx,
			func(c context.Context) error { var e error; current, e = s.Persistence.Read(c, a.UUID); return e },
		)
		if readErr != nil {
			retain = true
			return nil, s.internalError("resolve update reservation", errors.Join(reserveErr, readErr))
		}
		if current.UpdateRequest == nil || current.UpdateRequest.ID != r.ID {
			return nil, s.internalError("reserve update", reserveErr)
		}
		item = current
	}
	retain = true
	startCtx, stop := context.WithTimeout(ctx, 10*time.Second)
	startErr := s.Workflows.Start(startCtx, Request(item))
	stop()
	if startErr != nil {
		if errors.Is(startErr, ErrStartRejected) {
			_ = cleanup(ctx, func(c context.Context) error {
				_, e := s.Persistence.LockedUpdate(
					c,
					a.UUID,
					r.ID,
					func(current *persistence.InformationPackage) error {
						current.Status = enums.StatusError
						current.Failure = "Update workflow could not start."
						return nil
					},
				)
				return e
			})
			return nil, s.internalError("start update workflow", startErr)
		}
		var state ExecutionState
		inspectErr := cleanup(ctx, func(c context.Context) error {
			var e error
			state, e = s.Workflows.Inspect(c, Request(item).WorkflowID())
			return e
		})
		if inspectErr != nil || state == ExecutionAbsent {
			return nil, api.MakeUnavailable(
				fmt.Errorf("update start unresolved for information package %s; retained for reconciliation", a.UUID),
			)
		}
	}
	PublishUpdated(context.WithoutCancel(ctx), s.Events, item)
	return &api.UpdateResult{UUID: a.UUID.String()}, nil
}
