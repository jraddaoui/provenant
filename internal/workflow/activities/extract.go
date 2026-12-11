// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
package activities

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/artefactual-sdps/temporal-activities/archiveextract"
	"github.com/mholt/archives"

	"github.com/jraddaoui/provenant/internal/storage"
)

// Extract preflights all entries before the shared activity can write any file.
// It also compares extracted regular-file bytes with those read in preflight.
func Extract(ctx context.Context, source, dest string) (string, error) {
	f, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer f.Close()
	format, r, err := archives.Identify(ctx, source, f)
	if err != nil {
		return "", fmt.Errorf("identify archive: %w", err)
	}
	ex, ok := format.(archives.Extractor)
	if !ok {
		return "", errors.New("input must contain an archive, not only a compressed file")
	}
	entries := map[string]bool{}
	digests := map[string]string{}
	err = ex.Extract(ctx, r, func(ctx context.Context, e archives.FileInfo) error {
		name := strings.TrimSuffix(e.NameInArchive, "/")
		// A conventional root directory entry carries no logical content.
		if (name == "." || name == "") && e.IsDir() {
			return nil
		}
		name = strings.TrimPrefix(name, "./")
		if !storage.SafePath(name) {
			return fmt.Errorf("unsafe archive path %q", e.NameInArchive)
		}
		if _, ok := entries[name]; ok {
			return fmt.Errorf("duplicate archive path %q", name)
		}
		if e.LinkTarget != "" || (!e.IsDir() && !e.Mode().IsRegular()) {
			return fmt.Errorf("unsupported special entry %q", name)
		}
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if dir, exists := entries[parent]; exists && !dir {
				return fmt.Errorf("file/directory collision %q", parent)
			}
		}
		if !e.IsDir() {
			for old := range entries {
				if strings.HasPrefix(old, name+"/") {
					return fmt.Errorf("file/directory collision %q", name)
				}
			}
		}
		entries[name] = e.IsDir()
		if e.IsDir() {
			return nil
		}
		in, err := e.Open()
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, in)
		if err = errors.Join(err, in.Close(), ctx.Err()); err != nil {
			return err
		}
		digests[name] = fmt.Sprintf("%x", h.Sum(nil))
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("archive preflight: %w", err)
	}
	result, err := archiveextract.New(archiveextract.Config{}).
		Execute(ctx, &archiveextract.Params{SourcePath: source, DestPath: dest})
	if err != nil {
		return "", err
	}
	// The activity strips at most one wrapper below its generated directory.
	wrapper := ""
	if filepath.Dir(result.ExtractPath) != dest {
		wrapper = filepath.Base(result.ExtractPath) + "/"
	}
	root, err := os.OpenRoot(result.ExtractPath)
	if err != nil {
		return "", err
	}
	defer root.Close()
	count := 0
	err = filepath.WalkDir(result.ExtractPath, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return errors.New("extraction produced a special entry")
		}
		name, err := filepath.Rel(result.ExtractPath, p)
		if err != nil {
			return err
		}
		want, ok := digests[wrapper+filepath.ToSlash(name)]
		if !ok {
			return errors.New("unexpected extracted file")
		}
		in, err := root.Open(name)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, in)
		err = errors.Join(err, in.Close(), ctx.Err())
		if err != nil {
			return err
		}
		if fmt.Sprintf("%x", h.Sum(nil)) != want {
			return errors.New("extracted bytes differ from archive")
		}
		count++
		return nil
	})
	if err != nil {
		return "", err
	}
	if count != len(digests) {
		return "", errors.New("extraction omitted regular files")
	}
	return result.ExtractPath, nil
}
