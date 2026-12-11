// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

// Derived from Enduro session orchestration through Provenant Passage.
// SPDX-FileCopyrightText: Artefactual Systems Inc. and Enduro contributors
package workflow

import (
	"errors"
	"fmt"
	"time"

	"github.com/artefactual-sdps/temporal-activities/bucketdownload"
	"github.com/artefactual-sdps/temporal-activities/removepaths"
	"github.com/google/uuid"
	temporalsdk_temporal "go.temporal.io/sdk/temporal"
	temporalsdk_workflow "go.temporal.io/sdk/workflow"

	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/informationpackage"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/workflow/activities"
)

type Options struct {
	WorkflowQueue, ActivityQueue                                                       string
	SessionCreationTimeout, SessionExecutionTimeout, ActivityTimeout, HeartbeatTimeout time.Duration
}
type Workflow struct{ Options Options }

// A running activity may time out after its session has failed. ErrSessionFailed
// is only returned automatically when scheduling a subsequent activity, so also
// inspect the owning session before deciding whether the whole pipeline retries.
func sessionResult(info *temporalsdk_workflow.SessionInfo, err error) error {
	if info != nil && info.SessionState == temporalsdk_workflow.SessionStateFailed {
		return errors.Join(temporalsdk_workflow.ErrSessionFailed, err)
	}
	return err
}

func (w *Workflow) databaseContext(ctx temporalsdk_workflow.Context) temporalsdk_workflow.Context {
	return temporalsdk_workflow.WithActivityOptions(ctx, temporalsdk_workflow.ActivityOptions{
		TaskQueue:              w.Options.WorkflowQueue,
		StartToCloseTimeout:    30 * time.Second,
		ScheduleToCloseTimeout: 2 * time.Minute,
		RetryPolicy:            &temporalsdk_temporal.RetryPolicy{InitialInterval: time.Second, MaximumAttempts: 5},
	})
}

func (w *Workflow) Execute(ctx temporalsdk_workflow.Context, r informationpackage.CreateRequest) (err error) {
	dbctx := w.databaseContext(ctx)
	updateID := uuid.Nil
	if r.Update != nil {
		updateID = r.Update.ID
	}
	published := false
	defer func() {
		if err == nil || published {
			return
		}
		dc, _ := temporalsdk_workflow.NewDisconnectedContext(ctx)
		dc = w.databaseContext(dc)
		status := enums.StatusError
		if ctx.Err() != nil {
			status = enums.StatusCanceled
		}
		e := temporalsdk_workflow.ExecuteActivity(dc, activities.UpdateStatusName, activities.StatusParams{UUID: r.UUID, UpdateID: updateID, Status: status, Failure: err.Error()}).
			Get(dc, nil)
		if e != nil {
			err = errors.Join(err, fmt.Errorf("terminal database write: %w", e))
		}
	}()
	if err = temporalsdk_workflow.ExecuteActivity(dbctx, activities.UpdateStatusName, activities.StatusParams{UUID: r.UUID, UpdateID: updateID, Status: enums.StatusProcessing}).
		Get(dbctx, nil); err != nil {
		return err
	}
	var result outcome
	for attempt := 1; attempt <= 3; attempt++ {
		result, err = w.session(ctx, r, attempt)
		if result.Warning != "" {
			dc, _ := temporalsdk_workflow.NewDisconnectedContext(ctx)
			dc = w.databaseContext(dc)
			e := temporalsdk_workflow.ExecuteActivity(dc, activities.CleanupWarningName, activities.StatusParams{UUID: r.UUID, UpdateID: updateID, Failure: result.Warning}).
				Get(dc, nil)
			if e != nil {
				temporalsdk_workflow.GetLogger(ctx).Error("Cleanup warning persistence failed", "error", e)
			}
		}
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return err
		}
		if !errors.Is(err, temporalsdk_workflow.ErrSessionFailed) && !temporalsdk_temporal.IsCanceledError(err) {
			return err
		}
		if attempt < 3 {
			if err = temporalsdk_workflow.Sleep(ctx, 5*time.Second); err != nil {
				return err
			}
		}
	}
	if err != nil {
		return err
	}
	published = true
	if r.Update != nil {
		return nil
	} // Update publication finalizes under its row lock.
	// If this write fails, leave processing status for verified reconciliation.
	return temporalsdk_workflow.ExecuteActivity(dbctx, activities.FinalizeName, activities.ObjectParams{UUID: r.UUID, Object: result.Object}).
		Get(dbctx, nil)
}

type outcome struct {
	Object  ocfl.Created
	Warning string
}

func (w *Workflow) session(
	ctx temporalsdk_workflow.Context,
	r informationpackage.CreateRequest,
	attempt int,
) (result outcome, err error) {
	ctx = temporalsdk_workflow.WithActivityOptions(
		ctx,
		temporalsdk_workflow.ActivityOptions{
			TaskQueue:              w.Options.ActivityQueue,
			StartToCloseTimeout:    w.Options.ActivityTimeout,
			ScheduleToCloseTimeout: 3 * w.Options.ActivityTimeout,
			HeartbeatTimeout:       w.Options.HeartbeatTimeout,
			WaitForCancellation:    true,
			RetryPolicy: &temporalsdk_temporal.RetryPolicy{
				InitialInterval: time.Second,
				MaximumInterval: 10 * time.Second,
				MaximumAttempts: 3,
			},
		},
	)
	sess, err := temporalsdk_workflow.CreateSession(
		ctx,
		&temporalsdk_workflow.SessionOptions{
			CreationTimeout:  w.Options.SessionCreationTimeout,
			ExecutionTimeout: w.Options.SessionExecutionTimeout,
			HeartbeatTimeout: w.Options.HeartbeatTimeout / 2,
		},
	)
	if err != nil {
		return result, err
	}
	defer temporalsdk_workflow.CompleteSession(sess)
	var workspace string
	defer func() {
		info := temporalsdk_workflow.GetSessionInfo(sess)
		err = sessionResult(info, err)
		if workspace == "" {
			return
		}
		if info == nil || info.SessionState != temporalsdk_workflow.SessionStateOpen {
			result.Warning = "Session lost; abandoned scratch belongs to the old worker and is removed with its ephemeral pod volume."
			return
		}
		cleanup, _ := temporalsdk_workflow.NewDisconnectedContext(sess)
		cleanup = temporalsdk_workflow.WithActivityOptions(
			cleanup,
			temporalsdk_workflow.ActivityOptions{
				StartToCloseTimeout:    time.Minute,
				ScheduleToCloseTimeout: 2 * time.Minute,
				RetryPolicy:            &temporalsdk_temporal.RetryPolicy{MaximumAttempts: 1},
				WaitForCancellation:    true,
			},
		)
		if e := temporalsdk_workflow.ExecuteActivity(cleanup, removepaths.Name, &removepaths.Params{Paths: []string{workspace}}).
			Get(cleanup, nil); e != nil {
			result.Warning = "Scratch cleanup failed: " + e.Error()
			temporalsdk_workflow.GetLogger(ctx).Error("Scratch cleanup failed", "error", e)
		}
	}()
	short := temporalsdk_workflow.WithHeartbeatTimeout(sess, 0)
	if err = temporalsdk_workflow.ExecuteActivity(short, activities.CreateWorkspaceName, activities.WorkspaceParams{UUID: r.UUID, Attempt: attempt}).
		Get(short, &workspace); err != nil {
		return result, err
	}
	p := activities.LocalParams{Workspace: workspace, Request: r}
	if r.Update != nil {
		var prepared activities.PreparedUpdate
		if err = temporalsdk_workflow.ExecuteActivity(sess, activities.PrepareUpdateName, p).
			Get(sess, &prepared); err != nil {
			return result, err
		}
		p.Source, p.Directory = prepared.Source, prepared.Directory
	} else {
		if err = temporalsdk_workflow.ExecuteActivity(sess, bucketdownload.Name, &bucketdownload.Params{DirPath: workspace, FileName: r.Name, Key: r.SourceKey}).
			Get(sess, nil); err != nil {
			return result, err
		}
		if err = temporalsdk_workflow.ExecuteActivity(sess, activities.ExtractName, p).
			Get(sess, &p.Source); err != nil {
			return result, err
		}
	}
	if err = temporalsdk_workflow.ExecuteActivity(sess, activities.CreateObjectName, p).
		Get(sess, &result.Object); err != nil {
		return result, err
	}
	dbctx := w.databaseContext(ctx)
	op := activities.ObjectParams{UUID: r.UUID, Object: result.Object}
	if r.Update != nil {
		op.UpdateID = r.Update.ID
	}
	if err = temporalsdk_workflow.ExecuteActivity(dbctx, activities.ExpectName, op).Get(dbctx, nil); err != nil {
		return result, err
	}
	err = temporalsdk_workflow.ExecuteActivity(sess, activities.PublishName, op).Get(sess, nil)
	return result, err
}
