// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"gocloud.dev/blob"
	"gocloud.dev/gcerrors"

	"github.com/jraddaoui/provenant/internal/ocfl"
)

// baseReader uses the immutable version inventory even if a publication was
// interrupted between replacing the root inventory and its sidecar.
type baseReader struct {
	*Object
	version string
}

func (b baseReader) OpenFile(ctx context.Context, name string) (fs.File, error) {
	if name == "inventory.json" || name == "inventory.json.sha512" {
		name = b.version + "/" + name
	}
	return b.Object.OpenFile(ctx, name)
}

func (s *Storage) DownloadBase(
	ctx context.Context,
	objectPath, version, digest, id, dir string,
	reader ocfl.Reader,
) error {
	next, err := ocfl.NextVersion(version)
	if err != nil {
		return err
	}
	object, err := s.Object(objectPath)
	if err != nil {
		return err
	}
	base := baseReader{object, version}
	view, err := reader.Read(ctx, base, digest, id)
	if err != nil {
		return err
	}
	if view.Versions()[0].ID != version {
		return ocfl.ErrConflict
	}
	manifest := view.Manifest()
	names, err := object.List(ctx)
	if err != nil {
		return err
	}
	for _, name := range names {
		if strings.HasPrefix(name, next+"/") {
			continue
		}
		f, err := base.OpenFile(ctx, name)
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			_ = f.Close()
			return err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			_ = f.Close()
			return err
		}
		_, copyErr := io.Copy(out, &contextReader{ctx, f})
		if err := errors.Join(copyErr, out.Close(), f.Close()); err != nil {
			return err
		}
		if want, ok := manifest[name]; ok {
			local, err := os.Open(dst)
			if err != nil {
				return err
			}
			got, err := Hash(ctx, local)
			if err := errors.Join(err, local.Close()); err != nil {
				return err
			}
			if got != want {
				return fmt.Errorf("%w: %s", ocfl.ErrConflict, name)
			}
			delete(manifest, name)
		}
	}
	if len(manifest) != 0 {
		return fmt.Errorf("%w: missing base content", ocfl.ErrConflict)
	}
	got, err := FileHash(ctx, object, version+"/inventory.json")
	if err != nil {
		return err
	}
	if got != digest {
		return ocfl.ErrConflict
	}
	return nil
}

// PublishUpdate requires the caller to hold the package's database row lock.
// Only root inventory files may change. Every version file is create-only and
// verified, and retries accept only the recorded base or expected new head.
// External writers do not participate in this application lock.
func (s *Storage) PublishUpdate(ctx context.Context, c ocfl.Created, baseVersion, baseDigest string) error {
	next, err := ocfl.NextVersion(baseVersion)
	if err != nil || c.Version != next {
		return ocfl.ErrConflict
	}
	object, err := s.Object(c.ObjectPath)
	if err != nil {
		return err
	}
	entries, err := localFiles(ctx, c.Directory)
	if err != nil {
		return err
	}
	expected, byName := map[string]string{}, map[string]localEntry{}
	for _, e := range entries {
		expected[e.name] = e.digest
		byName[e.name] = e
	}
	if expected["inventory.json"] != c.InventoryDigest || expected[baseVersion+"/inventory.json"] != baseDigest {
		return ocfl.ErrConflict
	}
	existing, err := object.List(ctx)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	etags := map[string]string{}
	for _, name := range existing {
		want, ok := expected[name]
		if !ok {
			return fmt.Errorf("%w: unexpected key %s", ocfl.ErrConflict, name)
		}
		if name == "inventory.json" || name == "inventory.json.sha512" {
			attrs, err := s.Bucket.Attributes(ctx, object.Prefix+name)
			if err != nil {
				return err
			}
			etags[name] = attrs.ETag
		}
		got, err := FileHash(ctx, object, name)
		if err != nil {
			return err
		}
		allowed := got == want
		if name == "inventory.json" {
			allowed = allowed || got == baseDigest
		}
		if name == "inventory.json.sha512" {
			allowed = allowed || got == expected[baseVersion+"/inventory.json.sha512"]
		}
		if !allowed {
			return fmt.Errorf("%w: %s", ocfl.ErrConflict, name)
		}
		seen[name] = true
	}
	// Previously committed keys must still exist. Missing evidence is not repaired
	// silently from scratch, and only the new version may introduce physical keys.
	for name := range expected {
		if !seen[name] && !strings.HasPrefix(name, next+"/") {
			return fmt.Errorf("%w: missing committed key %s", ocfl.ErrConflict, name)
		}
	}
	for _, e := range entries {
		if e.name == "inventory.json" || e.name == "inventory.json.sha512" {
			continue
		}
		if err := s.putIdentical(ctx, object.Prefix+e.name, e); err != nil {
			return err
		}
	}
	for _, name := range []string{"inventory.json", "inventory.json.sha512"} {
		data, err := os.ReadFile(byName[name].path)
		if err != nil {
			return err
		}
		if err := s.replaceRoot(ctx, object.Prefix+name, data, etags[name]); err != nil {
			if gcerrors.Code(err) != gcerrors.FailedPrecondition {
				return err
			}
			// An identical overlapping attempt may already have written this key.
			got, readErr := FileHash(ctx, object, name)
			if readErr != nil {
				return readErr
			}
			if got != expected[name] {
				return fmt.Errorf("%w: root changed during publication", ocfl.ErrConflict)
			}
		}
	}
	return object.Check(ctx, expected)
}

// Conditional root writes remain fenced even if a database connection loses
// its lock while a storage request is still in flight. Updates require S3 v2
// conditional PUT support; the ordinary blob API has no If-Match option.
func (s *Storage) replaceRoot(ctx context.Context, key string, data []byte, etag string) error {
	if s.rootWriter != nil {
		return s.rootWriter(ctx, key, data, etag)
	}
	if etag == "" {
		return errors.New("missing root ETag for conditional publication")
	}
	return s.Bucket.WriteAll(ctx, key, data, &blob.WriterOptions{
		// Keep the already-buffered inventory in one conditional PUT.
		BufferSize: len(data) + 1,
		BeforeWrite: func(as func(any) bool) error {
			var input *transfermanager.UploadObjectInput
			if !as(&input) {
				return errors.New("OCFL updates require S3 v2 conditional writes")
			}
			input.IfMatch = &etag
			return nil
		},
	})
}
