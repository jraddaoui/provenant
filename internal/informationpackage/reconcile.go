// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package informationpackage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jraddaoui/provenant/internal/enums"
)

// Reconcile repairs interrupted starts and terminal writes using Temporal's
// authoritative execution status. Each sweep and external operation is bounded.
// Call at startup and periodically; it never deletes source evidence.
func (s *Service) Reconcile(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Snapshot IDs before changing statuses so offset paging cannot skip rows.
	const pageSize = 100
	var requests []CreateRequest
	var statuses []enums.Status
	for offset := 0; offset < 10000; offset += pageSize {
		items, err := s.Persistence.Active(ctx, pageSize, offset)
		if err != nil {
			return err
		}
		for _, a := range items {
			created := a.CreatedAt
			if a.UpdateRequest != nil {
				created = a.UpdateRequest.CreatedAt
			}
			if a.Status == enums.StatusQueued && time.Since(created) < time.Minute {
				continue // Allow the bounded upload initialization to finish first.
			}
			requests = append(requests, Request(a))
			statuses = append(statuses, a.Status)
		}
		if len(items) < pageSize {
			break
		}
	}
	var errs error
	for i, r := range requests {
		if ctx.Err() != nil {
			return errors.Join(errs, ctx.Err())
		}
		c, stop := context.WithTimeout(ctx, 3*time.Second)
		state, err := s.Workflows.Inspect(c, r.WorkflowID())
		stop()
		if err != nil {
			errs = errors.Join(errs, fmt.Errorf("inspect %s: %w", r.UUID, err))
			continue
		}
		if r.Update != nil {
			errs = errors.Join(errs, s.reconcileUpdate(ctx, r, state, statuses[i]))
			continue
		}
		// Recover only the same expected v1, after the workflow has stopped.
		if state != ExecutionRunning && state != ExecutionAbsent && state != ExecutionCanceled {
			a, e := s.Persistence.Read(ctx, r.UUID)
			if e != nil {
				errs = errors.Join(errs, e)
				continue
			}
			if a.ExpectedDigest != "" {
				if e = s.VerifyPublished(ctx, a); e == nil {
					item, e := s.Persistence.Finalize(ctx, a.UUID, a.ExpectedDigest)
					if e != nil {
						errs = errors.Join(errs, e)
					} else {
						PublishUpdated(ctx, s.Events, item)
					}
					continue
				}
				// A transient storage outage is not evidence that publication failed.
				errs = errors.Join(errs, e)
				continue
			}
		}
		var status enums.Status
		switch state {
		case ExecutionRunning:
			continue
		case ExecutionAbsent:
			if statuses[i] == enums.StatusQueued {
				c, stop := context.WithTimeout(ctx, 3*time.Second)
				err = s.Workflows.Start(c, r)
				stop()
				if errors.Is(err, ErrStartRejected) {
					status = enums.StatusError
				} else {
					if err != nil {
						errs = errors.Join(errs, err)
					}
					continue
				}
			} else {
				status = enums.StatusError
			}
		case ExecutionCanceled:
			status = enums.StatusCanceled
		default:
			status = enums.StatusError
		}
		a, err := s.Persistence.Update(ctx, r.UUID, status, "")
		if err != nil {
			errs = errors.Join(errs, err)
			continue
		}
		PublishUpdated(ctx, s.Events, a)
	}
	return errs
}
