// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package acceptance

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/google/uuid"
	buckettools "go.artefactual.dev/tools/bucket"
	"gocloud.dev/blob"
)

// TestLiveReset runs the real reset script, which deletes disposable app data.
func TestLiveReset(t *testing.T) {
	if os.Getenv("PROVENANT_ACCEPTANCE_RESET") != "1" {
		t.Skip("requires explicit destructive local reset opt-in")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	db, err := sql.Open("mysql", os.Getenv("PROVENANT_ACCEPTANCE_ROOT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	count := func(query string) int {
		t.Helper()
		var n int
		if err := db.QueryRowContext(ctx, query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	tables := count(
		"SELECT COUNT(*) FROM information_schema.tables WHERE table_schema IN ('temporal','temporal_visibility')",
	)
	namespaces := count("SELECT COUNT(*) FROM temporal.namespaces")
	executions := count("SELECT COUNT(*) FROM temporal.executions")
	if tables == 0 || namespaces == 0 || executions == 0 {
		t.Fatal("expected retained Temporal data before reset")
	}
	b, err := buckettools.NewWithConfig(ctx, &buckettools.Config{URL: os.Getenv("PROVENANT_S3_URL")})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	sentinel := "isolation/" + uuid.NewString()
	data := []byte("unrelated prefix must survive")
	if err = b.WriteAll(ctx, sentinel, data, nil); err != nil {
		t.Fatal(err)
	}
	defer b.Delete(context.WithoutCancel(ctx), sentinel)
	cmd := exec.CommandContext(ctx, "bash", "hack/reset.sh", "--confirm-reset-provenant")
	cmd.Dir = "../.."
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("reset: %v: %s", err, output)
	}
	if count("SELECT COUNT(*) FROM provenant.information_package") != 0 {
		t.Fatal("application database not empty")
	}
	if tables != count(
		"SELECT COUNT(*) FROM information_schema.tables WHERE table_schema IN ('temporal','temporal_visibility')",
	) ||
		namespaces != count("SELECT COUNT(*) FROM temporal.namespaces") ||
		executions > count("SELECT COUNT(*) FROM temporal.executions") {
		t.Fatal("Temporal data changed destructively")
	}
	prefix := os.Getenv("PROVENANT_ACCEPTANCE_PREFIX")
	if prefix == "" {
		prefix = "provenant/"
	}
	if _, err = b.List(&blob.ListOptions{Prefix: prefix}).Next(ctx); err != io.EOF {
		t.Fatalf("application prefix not empty: %v", err)
	}
	got, err := b.ReadAll(ctx, sentinel)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("unrelated prefix lost: %v", err)
	}
	t.Logf(
		"reset cleared app DB/prefix; retained sentinel, %d Temporal tables, %d namespaces and at least %d executions",
		tables,
		namespaces,
		executions,
	)
}
