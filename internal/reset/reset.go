// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

// Package reset implements the explicitly manual local PoC reset. The caller
// must stop application pods before invoking it, so local activities cannot
// continue writing after their Temporal execution is terminated.
package reset

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	temporalapi_enums "go.temporal.io/api/enums/v1"
	temporalapi_serviceerror "go.temporal.io/api/serviceerror"
	temporalapi_workflowservice "go.temporal.io/api/workflowservice/v1"

	"github.com/jraddaoui/provenant/internal/config"
	"github.com/jraddaoui/provenant/internal/db"
	"github.com/jraddaoui/provenant/internal/storage"
)

type TemporalAdmin interface {
	ListWorkflow(
		context.Context,
		*temporalapi_workflowservice.ListWorkflowExecutionsRequest,
	) (*temporalapi_workflowservice.ListWorkflowExecutionsResponse, error)
	TerminateWorkflow(context.Context, string, string, string, ...any) error
	DescribeWorkflowExecution(
		context.Context,
		string,
		string,
	) (*temporalapi_workflowservice.DescribeWorkflowExecutionResponse, error)
}

func ValidateScope(c config.Config) error {
	dsn, err := mysql.ParseDSN(c.Database.DSN)
	if err != nil || dsn.DBName != "provenant" || c.Temporal.Namespace != "provenant" {
		return errors.New("reset requires application database and Temporal namespace provenant")
	}
	u, err := url.Parse(c.Storage.URL)
	if err != nil || u.Scheme != "s3" || u.Host != "provenant" || u.Query().Get("endpoint") == "" {
		return errors.New("reset requires local provenant bucket with explicit endpoint")
	}
	if err := storage.ValidatePrefix(c.Storage.Prefix); err != nil {
		return err
	}
	return nil
}

func TerminateWorkflows(ctx context.Context, tc TemporalAdmin) error {
	// Visibility is eventually consistent. Re-scan from the beginning and inspect
	// actual execution status until the running query no longer returns application workflows.
	for {
		result, err := tc.ListWorkflow(ctx, &temporalapi_workflowservice.ListWorkflowExecutionsRequest{
			Namespace: "provenant",
			Query:     "WorkflowType IN ('create-ocfl', 'update-ocfl') AND ExecutionStatus = 'Running'",
			PageSize:  100,
		})
		if err != nil {
			return fmt.Errorf("list application workflows: %w", err)
		}
		if len(result.Executions) == 0 {
			return nil
		}
		for _, info := range result.Executions {
			id, run := info.Execution.GetWorkflowId(), info.Execution.GetRunId()
			if err := tc.TerminateWorkflow(ctx, id, run, "manual Provenant reset"); err != nil {
				if _, closed := errors.AsType[*temporalapi_serviceerror.NotFound](err); !closed {
					return fmt.Errorf("terminate %s: %w", id, err)
				}
			}
			for {
				desc, err := tc.DescribeWorkflowExecution(ctx, id, run)
				if err != nil {
					return fmt.Errorf("confirm termination %s: %w", id, err)
				}
				if desc.GetWorkflowExecutionInfo().GetStatus() != temporalapi_enums.WORKFLOW_EXECUTION_STATUS_RUNNING {
					break
				}
				if err := wait(ctx); err != nil {
					return err
				}
			}
		}
		if err := wait(ctx); err != nil {
			return err
		}
	}
}

func wait(ctx context.Context) error {
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// RecreateDatabase never touches Temporal's infrastructure databases.
func RecreateDatabase(ctx context.Context, dsn, rootPassword string) error {
	c, err := mysql.ParseDSN(dsn)
	if err != nil || c.DBName != "provenant" || rootPassword == "" {
		return errors.New("invalid reset database credentials/scope")
	}
	c.User, c.Passwd, c.DBName = "root", rootPassword, ""
	conn, err := db.Open(ctx, c.FormatDSN())
	if err != nil {
		return err
	}
	defer conn.Close()
	for _, query := range []string{"DROP DATABASE IF EXISTS provenant", "CREATE DATABASE provenant CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"} {
		if _, err := conn.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	return db.Migrate(ctx, dsn)
}
