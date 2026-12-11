// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
package informationpackage

import (
	"io"
	"testing"

	"github.com/artefactual-sdps/temporal-activities/bucketdownload"
	temporalsdk_testsuite "go.temporal.io/sdk/testsuite"
	"gocloud.dev/blob/memblob"

	"github.com/jraddaoui/provenant/internal/storage"
)

func TestUploadAndDownloadKeepSharedBucketOpen(t *testing.T) {
	ctx := t.Context()
	b := memblob.OpenBucket(nil)
	defer b.Close()
	s, err := storage.New(b, "app/")
	if err != nil {
		t.Fatal(err)
	}
	source := Bucket{Bucket: b, Prefix: s.SourcePrefix()}
	w, err := source.NewWriter(ctx, "one/test.zip")
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(w, "source")
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	var suite temporalsdk_testsuite.WorkflowTestSuite
	env := suite.NewTestActivityEnvironment()
	act := bucketdownload.New(b)
	env.RegisterActivity(act.Execute)
	if _, err = env.ExecuteActivity(
		act.Execute,
		&bucketdownload.Params{Key: s.SourcePrefix() + "one/test.zip", DirPath: t.TempDir(), FileName: "test.zip"},
	); err != nil {
		t.Fatal(err)
	}
	if err = b.WriteAll(ctx, "app/ocfl/metadata", []byte("output"), nil); err != nil {
		t.Fatalf("source access closed physical bucket: %v", err)
	}
}
