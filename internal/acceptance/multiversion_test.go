// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package acceptance

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	buckettools "go.artefactual.dev/tools/bucket"

	"github.com/jraddaoui/provenant/internal/testfixture"
)

// TestLiveMultiVersion installs synthetic history only in an explicitly selected
// disposable stack. The fixture remains available for browser acceptance/reset.
func TestLiveMultiVersion(t *testing.T) {
	base, dsn := os.Getenv("PROVENANT_ACCEPTANCE_URL"), os.Getenv("PROVENANT_ACCEPTANCE_DSN")
	if base == "" || dsn == "" {
		t.Skip("requires explicit disposable API, S3 and MySQL settings")
	}
	ctx := t.Context()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	b, err := buckettools.NewWithConfig(ctx, &buckettools.Config{URL: os.Getenv("PROVENANT_S3_URL")})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	prefix := os.Getenv("PROVENANT_ACCEPTANCE_PREFIX")
	if prefix == "" {
		prefix = "provenant/"
	}
	files, digest := testfixture.TwoVersions()
	id := strings.TrimPrefix(testfixture.ObjectID, "urn:uuid:")
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(testfixture.ObjectID)))
	objectPath := hash[:3] + "/" + hash[3:6] + "/" + hash[6:9] + "/" + hash
	root := t.TempDir()
	for name, data := range files {
		if err := b.WriteAll(ctx, prefix+"ocfl/"+objectPath+"/"+name, data, nil); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(root, "object", name), data)
	}
	output, err := exec.CommandContext(ctx, "rocfl", "-r", root, "validate", "--paths", "object").CombinedOutput()
	if err != nil {
		t.Fatalf("independent multi-version validation: %v: %s", err, output)
	}
	// Rehydrate the actual Storage Root metadata with one object at its layout path.
	storageRoot := t.TempDir()
	for _, name := range []string{"0=ocfl_1.1", "ocfl_layout.json", "extensions/0004-hashed-n-tuple-storage-layout/config.json"} {
		data, err := b.ReadAll(ctx, prefix+"ocfl/"+name)
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(storageRoot, name), data)
	}
	for name, data := range files {
		write(t, filepath.Join(storageRoot, objectPath, name), data)
	}
	output, err = exec.CommandContext(ctx, "rocfl", "-r", storageRoot, "validate").CombinedOutput()
	if err != nil {
		t.Fatalf("independent storage root/layout validation: %v: %s", err, output)
	}
	t.Log("rehydrated OCFL 1.1 Storage Root and 0004 layout validated independently")
	_, err = db.ExecContext(
		ctx,
		`INSERT INTO information_package (uuid,name,status,created_at,updated_at,source_key,source_size,source_sha256,object_id,object_path,expected_digest,inventory_digest,version) VALUES (?, 'Synthetic two-version fixture', 'completed', '2026-12-10 12:00:00', '2026-12-10 12:00:01', '', 0, '', ?, ?, ?, ?, 'v2') ON DUPLICATE KEY UPDATE updated_at=VALUES(updated_at), inventory_digest=VALUES(inventory_digest), expected_digest=VALUES(expected_digest)`,
		id,
		testfixture.ObjectID,
		objectPath,
		digest,
		digest,
	)
	if err != nil {
		t.Fatal(err)
	}
	var versions []struct{ ID string }
	if err = json.Unmarshal(
		request(ctx, t, "GET", base+"/information-packages/"+id+"/versions", "", nil, 200),
		&versions,
	); err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 || versions[0].ID != "v2" || versions[1].ID != "v1" {
		t.Fatalf("wrong menu: %+v", versions)
	}
	for version, want := range map[string]map[string]string{"v1": {"same.txt": "same", "changed.txt": "before", "oldname.txt": "renamed", "deleted.txt": "gone"}, "v2": {"same.txt": "same", "changed.txt": "after", "newname.txt": "renamed"}} {
		got := unpack(
			t,
			request(ctx, t, "GET", base+"/information-packages/"+id+"/download?version="+version, "", nil, 200),
		)
		if len(got) != len(want) {
			t.Fatalf("wrong %s state", version)
		}
		for name, value := range want {
			if string(got["content/"+name]) != value {
				t.Fatalf("wrong %s bytes for %s", version, name)
			}
		}
	}
	full := unpack(t, request(ctx, t, "GET", base+"/information-packages/"+id+"/download", "", nil, 200))
	if len(full) != len(files) {
		t.Fatal("wrong full export")
	}
	exported := t.TempDir()
	for name, data := range files {
		if string(full["object/"+name]) != string(data) {
			t.Fatal("full export differs")
		}
		write(t, filepath.Join(exported, "object", name), full["object/"+name])
	}
	output, err = exec.CommandContext(ctx, "rocfl", "-r", exported, "validate", "--paths", "object").CombinedOutput()
	if err != nil {
		t.Fatalf("independent full export validation: %v: %s", err, output)
	}
	t.Logf("%s: newest-first versions, both logical states and independent stored/export validation passed", id)
}
