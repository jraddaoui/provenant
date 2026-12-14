// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package acceptance

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jraddaoui/provenant/internal/db"
	"github.com/jraddaoui/provenant/internal/persistence"
	entclient "github.com/jraddaoui/provenant/internal/persistence/ent/client"
)

func updateBody(t *testing.T, names []string, value string) (string, []byte) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for _, name := range names {
		f, err := w.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return w.FormDataContentType(), b.Bytes()
}

// TestLiveOCFLUpdates exercises the real upload, MySQL reservation, Temporal
// update workflow and S3 publication using only a newly created test object.
func TestLiveOCFLUpdates(t *testing.T) {
	base := os.Getenv("PROVENANT_ACCEPTANCE_URL")
	if base == "" {
		t.Skip("requires an explicitly configured disposable local API")
	}
	ctx := t.Context()
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	initial := map[string]string{
		"chapters/one.txt":            "original chapter",
		"metadata/description.md":     "original metadata",
		"plain.bin":                   "unchanged",
		"chapters/caf\u00e9 +%#?.txt": "unicode and punctuation",
	}
	for name, value := range initial {
		f, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = io.WriteString(f, value); e != nil {
			t.Fatal(e)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	id := upload(ctx, t, base, "ocfl-update-acceptance.zip", archive.Bytes())
	wait(ctx, t, base, id, "completed")
	endpoint := base + "/information-packages/" + id
	var createdAt time.Time
	checkDates := func() {
		t.Helper()
		var current struct {
			CreatedAt time.Time `json:"created_at"`
			UpdatedAt time.Time `json:"updated_at"`
		}
		if err := json.Unmarshal(request(ctx, t, "GET", endpoint, "", nil, 200), &current); err != nil {
			t.Fatal(err)
		}
		if createdAt.IsZero() {
			createdAt = current.CreatedAt
		}
		var versions []struct{ Created time.Time }
		if err := json.Unmarshal(request(ctx, t, "GET", endpoint+"/versions", "", nil, 200), &versions); err != nil {
			t.Fatal(err)
		}
		if current.CreatedAt.IsZero() || !current.CreatedAt.Equal(createdAt) || len(versions) == 0 ||
			!current.UpdatedAt.Equal(versions[0].Created) {
			t.Fatalf("package dates do not match creation and current version: %+v, %+v", current, versions)
		}
		if dsn := os.Getenv("PROVENANT_ACCEPTANCE_DSN"); dsn != "" {
			conn, err := db.Open(ctx, dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			row, err := entclient.New(conn).Read(ctx, uuid.MustParse(id))
			if err != nil || !row.UpdatedAt.Equal(current.UpdatedAt) {
				t.Fatalf("last-updated date was not persisted: %+v, %v", row, err)
			}
			if row.UpdateRequest != nil {
				// An idempotent retry must retain the successful version's date.
				retried, err := entclient.New(conn).LockedUpdate(ctx, row.UUID, row.UpdateRequest.ID,
					func(*persistence.InformationPackage) error { return nil })
				if err != nil || !retried.UpdatedAt.Equal(current.UpdatedAt) {
					t.Fatalf("retry changed last-updated date: %+v, %v", retried, err)
				}
			}
		}
	}
	checkDates()
	post := func(kind, target, version string, names []string, value string, status int) {
		content, body := updateBody(t, names, value)
		query := url.Values{"kind": {kind}, "path": {target}, "version": {version}}
		request(ctx, t, "POST", endpoint+"/update?"+query.Encode(), content, bytes.NewReader(body), status)
	}
	unchanged := func(kind, target, name, version, value string) {
		t.Helper()
		var before, after struct {
			Version   string
			UpdatedAt time.Time `json:"updated_at"`
			Unchanged bool      `json:"update_unchanged"`
		}
		if err := json.Unmarshal(request(ctx, t, "GET", endpoint, "", nil, 200), &before); err != nil {
			t.Fatal(err)
		}
		files := unpack(t, request(ctx, t, "GET", endpoint+"/download", "", nil, 200))
		post(kind, target, version, []string{name}, value, 202)
		wait(ctx, t, base, id, "completed")
		if err := json.Unmarshal(request(ctx, t, "GET", endpoint, "", nil, 200), &after); err != nil {
			t.Fatal(err)
		}
		if !after.Unchanged || after.Version != before.Version || !after.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf(
				"identical %s changed the version/date or lost its outcome: before %+v, after %+v",
				kind,
				before,
				after,
			)
		}
		if got := unpack(
			t,
			request(ctx, t, "GET", endpoint+"/download", "", nil, 200),
		); !maps.EqualFunc(
			files,
			got,
			bytes.Equal,
		) {
			t.Fatalf("identical %s changed stored OCFL files", kind)
		}
		checkDates()
	}
	unchanged("edit-metadata", "metadata/description.md", "description.md", "v1", "original metadata")
	unchanged("modify-object", "chapters/one.txt", "one.txt", "v1", "original chapter")
	post("add-object", "", "v1", []string{"first.bin", "second.bin"}, "two", 400)
	for _, target := range []string{"../..", "new/../../outside", "/absolute", "new//nested", `new\nested`, "plain.bin/nested"} {
		post("add-object", target, "v1", []string{"new.bin"}, "new", 400)
		post("add-metadata", target, "v1", []string{"new.json"}, "new", 400)
	}
	post("add-metadata", "plain.bin", "v1", []string{"new.md"}, "new", 400)
	post("edit-metadata", "metadata", "v1", []string{"metadata"}, "new", 400)
	post("modify-object", "chapters/one.txt", "v1", []string{"wrong.txt"}, "new", 400)
	post("add-object", "", "v9", []string{"new.bin"}, "stale", 409)
	checkDates()
	versions := []map[string]string{initial}
	steps := []struct{ kind, target, name, value string }{
		{"add-object", "chapters/new/nested", "new.unknown", "arbitrary file type"},
		{"add-metadata", "new-metadata/descriptive", "more.json", "{\"title\":\"test\"}"},
		{"edit-metadata", "metadata/description.md", "description.md", "edited metadata"},
		{"modify-object", "chapters/one.txt", "one.txt", "updated chapter"},
	}
	var firstUpdateID uuid.UUID
	for i, step := range steps {
		post(step.kind, step.target, fmt.Sprintf("v%d", i+1), []string{step.name}, step.value, 202)
		wait(ctx, t, base, id, "completed")
		checkDates()
		var current struct {
			Version, Name string
			SourceSize    int64 `json:"source_size"`
			Unchanged     bool  `json:"update_unchanged"`
		}
		if err := json.Unmarshal(request(ctx, t, "GET", endpoint, "", nil, 200), &current); err != nil {
			t.Fatal(err)
		}
		if current.Version != fmt.Sprintf("v%d", i+2) || current.Name != "ocfl-update-acceptance.zip" ||
			current.SourceSize != int64(archive.Len()) || current.Unchanged {
			t.Fatalf("wrong object identity/version: %+v", current)
		}
		snapshot := maps.Clone(versions[len(versions)-1])
		target := step.target
		if i < 2 {
			target += "/" + step.name
		}
		snapshot[target] = step.value
		versions = append(versions, snapshot)
		if i == 0 && os.Getenv("PROVENANT_ACCEPTANCE_DSN") != "" {
			conn, err := db.Open(ctx, os.Getenv("PROVENANT_ACCEPTANCE_DSN"))
			if err != nil {
				t.Fatal(err)
			}
			row, err := entclient.New(conn).Read(ctx, uuid.MustParse(id))
			_ = conn.Close()
			if err != nil {
				t.Fatal(err)
			}
			firstUpdateID = row.UpdateRequest.ID
		}
	}
	unchanged("edit-metadata", "metadata/description.md", "description.md", "v5", "edited metadata")
	unchanged("modify-object", "chapters/one.txt", "one.txt", "v5", "updated chapter")
	for i, snapshot := range versions {
		got := unpack(t, request(ctx, t, "GET", endpoint+fmt.Sprintf("/download?version=v%d", i+1), "", nil, 200))
		if len(got) != len(snapshot) {
			t.Fatalf("v%d file count changed", i+1)
		}
		for name, value := range snapshot {
			if string(got["content/"+name]) != value {
				t.Fatalf("v%d changed bytes: %s", i+1, name)
			}
		}
	}
	// Two submissions for the same base must reserve exactly one next version.
	type result struct {
		status int
		err    error
	}
	results := make(chan result, 2)
	for i := range 2 {
		content, body := updateBody(t, []string{fmt.Sprintf("concurrent-%d.bin", i)}, "concurrent")
		req, err := http.NewRequestWithContext(
			ctx,
			"POST",
			endpoint+"/update?kind=add-object&path=&version=v5",
			bytes.NewReader(body),
		) // #nosec G704 -- Explicit operator-selected disposable acceptance API.
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", content)
		go func() {
			res, err := http.DefaultClient.Do(
				req,
			) // #nosec G704 -- Explicit operator-selected disposable acceptance API.
			if err != nil {
				results <- result{err: err}
				return
			}
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
			results <- result{status: res.StatusCode}
		}()
	}
	statuses := map[int]int{}
	for range 2 {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		statuses[r.status]++
	}
	if statuses[202] != 1 || statuses[409] != 1 {
		t.Fatalf("concurrent reservations: %+v", statuses)
	}
	wait(ctx, t, base, id, "completed")
	checkDates()
	if firstUpdateID != uuid.Nil {
		conn, err := db.Open(ctx, os.Getenv("PROVENANT_ACCEPTANCE_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		called := false
		_, err = entclient.New(conn).
			LockedUpdate(ctx, uuid.MustParse(id), firstUpdateID, func(*persistence.InformationPackage) error { called = true; return nil })
		if !errors.Is(err, persistence.ErrConflict) || called {
			t.Fatal("a delayed earlier update passed its database fence")
		}
	}
	full := unpack(t, request(ctx, t, "GET", endpoint+"/download", "", nil, 200))
	specialPath := "chapters/caf\u00e9 +%#?.txt"
	query := url.Values{"version": {"v1"}, "path": {specialPath}}
	got := request(ctx, t, "GET", endpoint+"/download?"+query.Encode(), "", nil, 200)
	if string(got) != initial[specialPath] {
		t.Fatalf("individual download changed bytes at %q", specialPath)
	}
	for name, want := range map[string]string{
		"object/v1/content/" + specialPath:                     initial[specialPath],
		"object/v1/content/chapters/one.txt":                   initial["chapters/one.txt"],
		"object/v1/content/metadata/description.md":            initial["metadata/description.md"],
		"object/v1/content/plain.bin":                          initial["plain.bin"],
		"object/v2/content/chapters/new/nested/new.unknown":    steps[0].value,
		"object/v3/content/new-metadata/descriptive/more.json": steps[1].value,
		"object/v4/content/metadata/description.md":            steps[2].value,
		"object/v5/content/chapters/one.txt":                   steps[3].value,
	} {
		if got := string(full[name]); got != want {
			t.Errorf("wrong physical content at %q: got %q, want %q", name, got, want)
		}
	}
	root := t.TempDir()
	for name, data := range full {
		write(t, filepath.Join(root, name), data)
	}
	output, err := exec.CommandContext(ctx, "rocfl", "-r", root, "validate", "--paths", "object").CombinedOutput()
	if err != nil {
		t.Fatalf("independent validation: %v: %s", err, output)
	}
	t.Logf(
		"%s: all four update types, unchanged replacements, single-file/path/stale guards, v1-v5 history, concurrent v6 reservation and rocfl validation passed",
		id,
	)
}
