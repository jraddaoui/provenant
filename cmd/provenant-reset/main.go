// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	buckettools "go.artefactual.dev/tools/bucket"
	temporalsdk_client "go.temporal.io/sdk/client"

	"github.com/jraddaoui/provenant/internal/config"
	"github.com/jraddaoui/provenant/internal/reset"
	"github.com/jraddaoui/provenant/internal/storage"
)

func run() error {
	file := flag.String("config", "/etc/provenant/provenant.toml", "configuration path")
	confirm := flag.Bool(
		"confirm-reset-provenant",
		false,
		"confirm application pods are stopped and delete local PoC application data",
	)
	flag.Parse()
	if !*confirm {
		return errors.New("requires --confirm-reset-provenant; invoke through hack/reset.sh")
	}
	c, err := config.Load(*file)
	if err != nil {
		return err
	}
	if err := reset.ValidateScope(c); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	tc, err := temporalsdk_client.DialContext(
		ctx,
		temporalsdk_client.Options{HostPort: c.Temporal.Address, Namespace: c.Temporal.Namespace},
	)
	if err != nil {
		return err
	}
	defer tc.Close()
	if err := reset.TerminateWorkflows(ctx, tc); err != nil {
		return err
	}
	bucket, err := buckettools.NewWithConfig(ctx, &buckettools.Config{URL: c.Storage.URL})
	if err != nil {
		return err
	}
	defer bucket.Close()
	store, err := storage.New(bucket, c.Storage.Prefix)
	if err != nil {
		return err
	}
	if err = store.Clear(ctx); err != nil {
		return err
	}
	if err := reset.RecreateDatabase(ctx, c.Database.DSN, os.Getenv("MYSQL_ROOT_PASSWORD")); err != nil {
		return err
	}
	fmt.Println("Reset application database and configured storage prefix; Temporal history retained.")
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
