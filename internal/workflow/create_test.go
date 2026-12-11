// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package workflow

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/artefactual-sdps/temporal-activities/bucketdownload"
	"github.com/artefactual-sdps/temporal-activities/removepaths"
	"github.com/google/uuid"
	temporalsdk_activity "go.temporal.io/sdk/activity"
	temporalsdk_temporal "go.temporal.io/sdk/temporal"
	temporalsdk_testsuite "go.temporal.io/sdk/testsuite"
	temporalsdk_worker "go.temporal.io/sdk/worker"

	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/informationpackage"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/workflow/activities"
)

func TestCreateWorkflowRecovery(t *testing.T) {
	for _, scenario := range []string{"success", "unavailable source", "extract failure", "session retry", "publication retry", "final database failure", "cleanup failure", "update success", "update session retry", "update publication retry"} {
		t.Run(scenario, func(t *testing.T) {
			isUpdate := strings.HasPrefix(scenario, "update ")
			scenario = strings.TrimPrefix(scenario, "update ")
			var suite temporalsdk_testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetWorkerOptions(temporalsdk_worker.Options{EnableSessionWorker: true})
			reg := func(name string, fn any) {
				env.RegisterActivityWithOptions(fn, temporalsdk_activity.RegisterOptions{Name: name})
			}
			statuses := []enums.Status{}
			workspaces, downloads, extracts, publishes, finals := 0, 0, 0, 0, 0
			warning := ""
			fail := func() error {
				return temporalsdk_temporal.NewNonRetryableApplicationError("injected failure", "test", nil)
			}
			reg(activities.UpdateStatusName, func(ctx context.Context, p activities.StatusParams) error {
				statuses = append(statuses, p.Status)
				return nil
			})
			reg(
				activities.CleanupWarningName,
				func(ctx context.Context, p activities.StatusParams) error { warning = p.Failure; return nil },
			)
			reg(activities.ExpectName, func(ctx context.Context, p activities.ObjectParams) error { return nil })
			reg(activities.FinalizeName, func(ctx context.Context, p activities.ObjectParams) error {
				finals++
				if scenario == "final database failure" {
					return fail()
				}
				return nil
			})
			reg(
				activities.CreateWorkspaceName,
				func(ctx context.Context, p activities.WorkspaceParams) (string, error) {
					workspaces++
					return "/scratch/work", nil
				},
			)
			reg(
				bucketdownload.Name,
				func(ctx context.Context, p *bucketdownload.Params) (*bucketdownload.Result, error) {
					downloads++
					if scenario == "unavailable source" {
						return nil, fail()
					}
					return &bucketdownload.Result{}, nil
				},
			)
			reg(activities.ExtractName, func(ctx context.Context, p activities.LocalParams) (string, error) {
				extracts++
				if scenario == "extract failure" {
					return "", fail()
				}
				if scenario == "session retry" && extracts == 1 {
					return "", temporalsdk_temporal.NewCanceledError("lost session")
				}
				return "/scratch/work/extract", nil
			})
			reg(activities.CreateObjectName, func(ctx context.Context, p activities.LocalParams) (ocfl.Created, error) {
				return ocfl.Created{
					Directory:       "/scratch/work/object",
					ObjectPath:      "abc",
					InventoryDigest: "digest",
					Version:         "v1",
				}, nil
			})
			reg(
				activities.PrepareUpdateName,
				func(ctx context.Context, p activities.LocalParams) (activities.PreparedUpdate, error) {
					downloads++
					if p.Request.Update == nil {
						t.Error("lost update inputs")
					}
					if scenario == "session retry" && downloads == 1 {
						return activities.PreparedUpdate{}, temporalsdk_temporal.NewCanceledError("lost session")
					}
					return activities.PreparedUpdate{
						Source:    "/scratch/work/uploads",
						Directory: "/scratch/work/base",
					}, nil
				},
			)
			reg(activities.PublishName, func(ctx context.Context, p activities.ObjectParams) error {
				publishes++
				if scenario == "publication retry" && publishes == 1 {
					return errors.New("temporary write")
				}
				return nil
			})
			reg(removepaths.Name, func(ctx context.Context, p *removepaths.Params) (*removepaths.Result, error) {
				if scenario == "cleanup failure" {
					return nil, fail()
				}
				return &removepaths.Result{}, nil
			})
			w := Workflow{
				Options: Options{
					WorkflowQueue:           "workflow",
					ActivityQueue:           "session",
					SessionCreationTimeout:  time.Minute,
					SessionExecutionTimeout: time.Hour,
					ActivityTimeout:         time.Minute,
					HeartbeatTimeout:        10 * time.Second,
				},
			}
			r := informationpackage.CreateRequest{UUID: uuid.New(), Name: "archive.zip"}
			if isUpdate {
				r.Update = &persistence.ObjectUpdate{ID: uuid.New(), Change: ocfl.Change{Kind: ocfl.AddObject}}
			}
			env.ExecuteWorkflow(w.Execute, r)
			if isUpdate && (extracts != 0 || finals != 0) {
				t.Fatal("update used archive extraction or create finalization")
			}
			wantFailure := scenario == "extract failure" || scenario == "unavailable source" ||
				scenario == "final database failure"
			if (env.GetWorkflowError() != nil) != wantFailure {
				t.Fatal(env.GetWorkflowError())
			}
			if scenario == "session retry" && (workspaces != 2 || downloads != 2) {
				t.Fatal("lost session reused scratch")
			}
			if scenario == "publication retry" && publishes != 2 {
				t.Fatal("publication was not retried")
			}
			if scenario == "final database failure" && statuses[len(statuses)-1] != enums.StatusProcessing {
				t.Fatal("published object lost reconciliation eligibility")
			}
			if (scenario == "extract failure" || scenario == "unavailable source") &&
				(finals != 0 || statuses[len(statuses)-1] != enums.StatusError) {
				t.Fatal("failed extraction completed")
			}
			if scenario == "cleanup failure" && warning == "" {
				t.Fatal("cleanup failure hidden")
			}
		})
	}
}
