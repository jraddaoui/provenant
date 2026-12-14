// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

// Package acceptance tests the explicitly configured disposable running stack.
package acceptance

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mholt/archives"
	buckettools "go.artefactual.dev/tools/bucket"
	"gocloud.dev/blob"
)

var payload = map[string]string{
	".hidden":              "hidden",
	"nested/empty":         "",
	"copy":                 "reused bytes",
	"nested/caf\u00e9.txt": "reused bytes",
	"metadata.xml":         "<metadata>original</metadata>\n",
}

type item struct {
	UUID, Status, Failure string
	CreatedAt             string `json:"created_at"`
}

func request(ctx context.Context, t *testing.T, method, url, content string, body io.Reader, status int) []byte {
	t.Helper()
	req, err := http.NewRequestWithContext(
		ctx,
		method,
		url,
		body,
	) // #nosec G704 -- Explicit operator-selected acceptance endpoint.
	if err != nil {
		t.Fatal(err)
	}
	if content != "" {
		req.Header.Set("Content-Type", content)
	}
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- Explicit operator-selected acceptance endpoint.
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != status {
		t.Fatalf("%s: status %d, want %d: %s", url, res.StatusCode, status, data)
	}
	return data
}

func upload(ctx context.Context, t *testing.T, base, name string, data []byte) string {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	f, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(data)
	w.Close()
	var v item
	json.Unmarshal(request(ctx, t, "POST", base+"/information-packages/upload", w.FormDataContentType(), &b, 202), &v)
	if v.UUID == "" {
		t.Fatal("missing UUID")
	}
	return v.UUID
}

func wait(ctx context.Context, t *testing.T, base, id, want string) item {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		var v item
		json.Unmarshal(request(ctx, t, "GET", base+"/information-packages/"+id, "", nil, 200), &v)
		if v.Status == "completed" || v.Status == "error" || v.Status == "canceled" {
			if v.Status != want {
				t.Fatalf("status %s want %s: %s", v.Status, want, v.Failure)
			}
			return v
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("workflow did not finish")
	return item{}
}

func unpack(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, f := range r.File {
		if !filepath.IsLocal(f.Name) || strings.Contains(f.Name, "\\") {
			t.Fatal("unsafe export path")
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = b
	}
	return out
}

func TestLiveFormatsStorageAndDownloads(t *testing.T) {
	base := os.Getenv("PROVENANT_ACCEPTANCE_URL")
	if base == "" {
		t.Skip("set PROVENANT_ACCEPTANCE_URL and PROVENANT_S3_URL for the disposable local stack")
	}
	ctx := t.Context()
	b, err := buckettools.NewWithConfig(ctx, &buckettools.Config{URL: os.Getenv("PROVENANT_S3_URL")})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	prefix := os.Getenv("PROVENANT_ACCEPTANCE_PREFIX")
	if prefix == "" {
		prefix = "provenant/"
	}
	artifacts := os.Getenv("PROVENANT_ACCEPTANCE_ARTIFACTS")
	if artifacts == "" {
		artifacts = t.TempDir()
	}
	os.MkdirAll(artifacts, 0o700) // #nosec G703 -- Operator-selected acceptance artifact directory.
	v, err := exec.CommandContext(ctx, "rocfl", "--version").Output()
	if err != nil || strings.TrimSpace(string(v)) != "rocfl 1.7.0" {
		t.Fatal("acceptance requires rocfl 1.7.0")
	}
	var tarData bytes.Buffer
	tw := tar.NewWriter(&tarData)
	for name, value := range payload {
		tw.WriteHeader(&tar.Header{Name: "wrapper/" + name, Mode: 0o600, Size: int64(len(value))})
		tw.Write([]byte(value))
	}
	tw.Close()
	formats := map[string][]byte{"package.tar": tarData.Bytes()}
	var zipData bytes.Buffer
	zw := zip.NewWriter(&zipData)
	for name, value := range payload {
		f, _ := zw.Create("wrapper/" + name)
		io.WriteString(f, value)
	}
	zw.Close()
	formats["package.zip"] = zipData.Bytes()
	compressors := map[string]interface {
		OpenWriter(io.Writer) (io.WriteCloser, error)
	}{".tar.br": archives.Brotli{}, ".tar.bz2": archives.Bz2{}, ".tar.gz": archives.Gz{}, ".tgz": archives.Gz{}, ".tbz2": archives.Bz2{}, ".tar.lz4": archives.Lz4{}, ".tar.lz": archives.Lzip{}, ".tar.mz": archives.MinLZ{}, ".tar.sz": archives.Sz{}, ".tar.s2": archives.Sz{S2: archives.S2{SnappyIncompatible: true}}, ".tar.xz": archives.Xz{}, ".txz": archives.Xz{}, ".tar.zz": archives.Zlib{}, ".tar.zst": archives.Zstd{}}
	for ext, c := range compressors {
		var out bytes.Buffer
		w, err := c.OpenWriter(&out)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(tarData.Bytes())
		if err = w.Close(); err != nil {
			t.Fatal(err)
		}
		formats["package"+ext] = out.Bytes()
	}
	for _, name := range []string{"valid.7z", "valid.rar"} {
		formats[name], err = os.ReadFile("../workflow/activities/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range formats {
		t.Run(name, func(t *testing.T) {
			id := upload(ctx, t, base, name, data)
			a := wait(ctx, t, base, id, "completed")
			objectID := "urn:uuid:" + id
			hash := fmt.Sprintf("%x", sha256.Sum256([]byte(objectID)))
			objectPath := hash[:3] + "/" + hash[3:6] + "/" + hash[6:9] + "/" + hash
			source, err := b.ReadAll(ctx, prefix+"uploads/"+id+"/"+name)
			if err != nil || !bytes.Equal(source, data) {
				t.Fatalf("source archive changed: %v", err)
			}
			versions := request(ctx, t, "GET", base+"/information-packages/"+id+"/versions", "", nil, 200)
			var vs []struct{ ID, Created string }
			json.Unmarshal(versions, &vs)
			if len(vs) != 1 || vs[0].ID != "v1" || vs[0].Created != a.CreatedAt {
				t.Fatalf("wrong version metadata: %s", versions)
			}
			fullData := request(ctx, t, "GET", base+"/information-packages/"+id+"/download", "", nil, 200)
			full := unpack(t, fullData)
			snapshot := unpack(
				t,
				request(ctx, t, "GET", base+"/information-packages/"+id+"/download?version=v1", "", nil, 200),
			)
			if len(snapshot) != len(payload) {
				t.Fatalf("logical file count %d", len(snapshot))
			}
			for n, want := range payload {
				if string(snapshot["content/"+n]) != want {
					t.Fatalf("changed logical bytes %s", n)
				}
			}
			objectPrefix := prefix + "ocfl/" + objectPath + "/"
			it := b.List(&blob.ListOptions{Prefix: objectPrefix})
			count := 0
			root := filepath.Join(artifacts, id, "stored")
			export := filepath.Join(artifacts, id, "export")
			os.MkdirAll(root, 0o700)   // #nosec G703 -- Under the operator-selected artifact directory.
			os.MkdirAll(export, 0o700) // #nosec G703 -- Under the operator-selected artifact directory.
			for {
				key, e := it.Next(ctx)
				if e == io.EOF {
					break
				}
				if e != nil {
					t.Fatal(e)
				}
				rel := strings.TrimPrefix(key.Key, objectPrefix)
				stored, e := b.ReadAll(ctx, key.Key)
				if e != nil {
					t.Fatal(e)
				}
				if !bytes.Equal(stored, full["object/"+rel]) {
					t.Fatalf("full export differs: %s", rel)
				}
				count++
				write(t, filepath.Join(root, "object", rel), stored)
			}
			if count != len(full) {
				t.Fatal("full export omitted or added files")
			}
			for n, data := range full {
				write(t, filepath.Join(export, n), data)
			}
			for _, dir := range []string{root, export} {
				cmd := exec.CommandContext(
					ctx,
					"rocfl",
					"-r",
					dir,
					"validate",
					"--paths",
					"object",
				) // #nosec G702 -- Fixed executable/arguments; operator-selected output directory, no shell.
				output, e := cmd.CombinedOutput()
				if e != nil {
					t.Fatalf("independent validation: %v: %s", e, output)
				}
				write(t, filepath.Join(filepath.Dir(dir), filepath.Base(dir)+"-rocfl.txt"), output)
			}
			request(ctx, t, "GET", base+"/information-packages/"+id+"/download?version=v2", "", nil, 404)
			request(ctx, t, "GET", base+"/information-packages/"+id+"/download?version=latest", "", nil, 400)
			write(t, filepath.Join(artifacts, id, "object.zip"), fullData)
			t.Logf("%s: %s, exact source/full/version bytes and rocfl passed", name, id)
		})
	}
	for _, name := range []string{"encrypted.7z", "encrypted.rar", "multipart.part1.rar"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../workflow/activities/testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}
			id := upload(ctx, t, base, name, data)
			wait(ctx, t, base, id, "error")
			request(ctx, t, "GET", base+"/information-packages/"+id+"/download", "", nil, 409)
		})
	}
	for name, data := range map[string][]byte{"unsupported.bin": []byte("not an archive"), "corrupt.zip": []byte("PK\x03\x04broken")} {
		t.Run(name, func(t *testing.T) { id := upload(ctx, t, base, name, data); wait(ctx, t, base, id, "error") })
	}
	// One bucket, isolated uploads/OCFL prefixes, no persisted export ZIP or reports.
	it := b.List(&blob.ListOptions{Prefix: prefix + "ocfl/"})
	for {
		key, e := it.Next(ctx)
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		if strings.HasSuffix(key.Key, ".zip") || strings.Contains(key.Key, "report") {
			t.Fatalf("unexpected artifact: %s", key.Key)
		}
	}
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	// #nosec G703 -- The operator explicitly chooses the acceptance output directory.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	// #nosec G703 -- The operator explicitly chooses the acceptance output directory.
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
