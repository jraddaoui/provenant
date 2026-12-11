// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
package activities

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractPreflight(t *testing.T) {
	for _, tc := range []struct {
		name  string
		paths []string
		bad   bool
	}{
		{"preserve", []string{"wrapper/.hidden", "wrapper/dir/caf\u00e9.txt", "wrapper/empty"}, false},
		{"traversal", []string{"../outside"}, true},
		{"absolute", []string{"/outside"}, true},
		{"duplicate", []string{"a", "a"}, true},
		{"collision", []string{"a", "a/b"}, true},
		{"backslash", []string{"..\\outside"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			name := filepath.Join(dir, "package.zip")
			f, _ := os.Create(name)
			z := zip.NewWriter(f)
			for _, p := range tc.paths {
				w, _ := z.Create(p)
				if p != "wrapper/empty" {
					w.Write([]byte("content"))
				}
			}
			z.Close()
			f.Close()
			got, err := Extract(context.Background(), name, dir)
			if tc.bad {
				if err == nil {
					t.Fatal("accepted unsafe entries")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Base(got) != "wrapper" {
				t.Fatalf("wrong normalized root %s", got)
			}
			if b, err := os.ReadFile(filepath.Join(got, ".hidden")); err != nil || string(b) != "content" {
				t.Fatalf("lost hidden file: %v", err)
			}
		})
	}
}

func TestArchiveFixtures(t *testing.T) {
	for _, name := range []string{"valid.7z", "valid.rar", "encrypted.7z", "encrypted.rar", "multipart.part1.rar"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			src := filepath.Join(dir, name)
			os.WriteFile(src, data, 0o600) // #nosec G703 -- Test fixture name under t.TempDir, not archive contents.
			root, err := Extract(t.Context(), src, dir)
			if name != "valid.7z" && name != "valid.rar" {
				if err == nil {
					t.Fatal("accepted encrypted or multipart archive")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for path, want := range map[string]string{".hidden": "hidden", "nested/empty": "", "copy": "reused bytes", "nested/caf\u00e9.txt": "reused bytes", "metadata.xml": "<metadata>original</metadata>\n"} {
				b, err := os.ReadFile(filepath.Join(root, path))
				if err != nil || string(b) != want {
					t.Fatalf("lost %s: %v", path, err)
				}
			}
		})
	}
}

func TestRejectSpecialAndBareCompressed(t *testing.T) {
	for _, kind := range []byte{tar.TypeSymlink, tar.TypeLink, tar.TypeFifo, tar.TypeChar, tar.TypeBlock} {
		t.Run(string(kind), func(t *testing.T) {
			dir := t.TempDir()
			src := filepath.Join(dir, "special.tar")
			var data bytes.Buffer
			tw := tar.NewWriter(&data)
			h := &tar.Header{Name: "special", Typeflag: kind, Mode: 0o600}
			if kind == tar.TypeSymlink || kind == tar.TypeLink {
				h.Linkname = "elsewhere"
			}
			if err := tw.WriteHeader(h); err != nil {
				t.Fatal(err)
			}
			tw.Close()
			os.WriteFile(src, data.Bytes(), 0o600)
			if _, err := Extract(t.Context(), src, dir); err == nil {
				t.Fatal("accepted special entry")
			}
		})
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "text.gz")
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	gz.Write([]byte("only a compressed file"))
	gz.Close()
	os.WriteFile(src, data.Bytes(), 0o600)
	if _, err := Extract(t.Context(), src, dir); err == nil {
		t.Fatal("accepted bare compressed file")
	}
}
