// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
package activities

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/mholt/archives"
)

func TestCompressedArchiveMatrix(t *testing.T) {
	compressors := map[string]interface {
		OpenWriter(io.Writer) (io.WriteCloser, error)
	}{".tar.br": archives.Brotli{}, ".tar.bz2": archives.Bz2{}, ".tar.gz": archives.Gz{}, ".tgz": archives.Gz{}, ".tbz2": archives.Bz2{}, ".tar.lz4": archives.Lz4{}, ".tar.lz": archives.Lzip{}, ".tar.mz": archives.MinLZ{}, ".tar.sz": archives.Sz{}, ".tar.s2": archives.Sz{S2: archives.S2{SnappyIncompatible: true}}, ".tar.xz": archives.Xz{}, ".txz": archives.Xz{}, ".tar.zz": archives.Zlib{}, ".tar.zst": archives.Zstd{}}
	files := map[string]string{
		"wrapper/.hidden":           "hidden",
		"wrapper/dir/caf\u00e9.txt": "duplicate",
		"wrapper/copy":              "duplicate",
		"wrapper/zero":              "",
	}
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	for name, value := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(value))}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(value))
	}
	tw.Close()
	for ext, c := range compressors {
		t.Run(ext, func(t *testing.T) {
			dir := t.TempDir()
			name := filepath.Join(dir, "package"+ext)
			f, err := os.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			w, err := c.OpenWriter(f)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = io.Copy(w, bytes.NewReader(raw.Bytes())); err != nil {
				t.Fatal(err)
			}
			if err = w.Close(); err != nil {
				t.Fatal(err)
			}
			f.Close()
			root, err := Extract(context.Background(), name, dir)
			if err != nil {
				t.Fatal(err)
			}
			for name, value := range files {
				b, err := os.ReadFile(filepath.Join(root, name[len("wrapper/"):]))
				if err != nil || string(b) != value {
					t.Fatalf("lost %s: %v", name, err)
				}
			}
		})
	}
}
