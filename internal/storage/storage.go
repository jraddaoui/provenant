// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

// Package storage scopes a single physical bucket and publishes immutable trees.
package storage

import (
	"context"
	"crypto/sha512"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"gocloud.dev/blob"
	"gocloud.dev/gcerrors"

	"github.com/jraddaoui/provenant/internal/ocfl"
)

func SafePath(p string) bool {
	if p == "." || !fs.ValidPath(p) || strings.ContainsAny(p, "\\:") {
		return false
	}
	for _, r := range p {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func ValidatePrefix(p string) error {
	if !strings.HasSuffix(p, "/") || !SafePath(strings.TrimSuffix(p, "/")) {
		return errors.New("storage prefix must be a nonempty relative path ending in /")
	}
	return nil
}

type Storage struct {
	Bucket     *blob.Bucket
	Prefix     string
	rootWriter func(context.Context, string, []byte, string) error
}

func New(b *blob.Bucket, prefix string) (*Storage, error) {
	if err := ValidatePrefix(prefix); err != nil {
		return nil, err
	}
	return &Storage{Bucket: b, Prefix: prefix}, nil
}

// PrefixedBucket consumes its input handle; scope keys on the one open bucket.
func (s *Storage) SourcePrefix() string { return s.Prefix + "uploads/" }

func (s *Storage) Object(objectPath string) (*Object, error) {
	if !SafePath(objectPath) {
		return nil, fs.ErrInvalid
	}
	return &Object{Bucket: s.Bucket, Prefix: s.Prefix + "ocfl/" + objectPath + "/"}, nil
}

type Object struct {
	Bucket *blob.Bucket
	Prefix string
}

func (o *Object) OpenFile(ctx context.Context, name string) (fs.File, error) {
	if !SafePath(name) {
		return nil, fs.ErrInvalid
	}
	r, err := o.Bucket.NewReader(ctx, o.Prefix+name, nil)
	if gcerrors.Code(err) == gcerrors.NotFound {
		return nil, fs.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	return &file{Reader: r, name: name}, nil
}

type file struct {
	*blob.Reader
	name string
}

func (f *file) Stat() (fs.FileInfo, error) { return info{name: path.Base(f.name), size: f.Size()}, nil }

type info struct {
	name string
	size int64
}

func (i info) Name() string     { return i.name }
func (i info) Size() int64      { return i.size }
func (info) Mode() fs.FileMode  { return 0o400 }
func (info) ModTime() time.Time { return time.Time{} }
func (info) IsDir() bool        { return false }
func (info) Sys() any           { return nil }
func (o *Object) List(ctx context.Context) ([]string, error) {
	files, err := o.FileSizes(ctx)
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(files)), nil
}

// FileSizes returns relative file paths and their stored byte lengths from the
// bucket listing, without opening payload files.
func (o *Object) FileSizes(ctx context.Context) (map[string]int64, error) {
	out := make(map[string]int64)
	it := o.Bucket.List(&blob.ListOptions{Prefix: o.Prefix})
	for {
		item, err := it.Next(ctx)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		name := strings.TrimPrefix(item.Key, o.Prefix)
		if !SafePath(name) {
			return nil, fmt.Errorf("unsafe stored path %q", name)
		}
		if item.Size < 0 {
			return nil, fmt.Errorf("invalid stored size for %q", name)
		}
		out[name] = item.Size
	}
	return out, nil
}

func Hash(ctx context.Context, r io.Reader) (string, error) {
	h := sha512.New()
	_, err := io.Copy(h, &contextReader{ctx, r})
	return fmt.Sprintf("%x", h.Sum(nil)), err
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r *contextReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}

func FileHash(ctx context.Context, src ocfl.ReadFS, name string) (string, error) {
	f, err := src.OpenFile(ctx, name)
	if err != nil {
		return "", err
	}
	dig, err := Hash(ctx, f)
	return dig, errors.Join(err, f.Close())
}

type localEntry struct{ name, path, digest string }

func localFiles(ctx context.Context, dir string) ([]localEntry, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	out := []localEntry{}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return errors.New("non-regular output")
		}
		name, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if !SafePath(name) {
			return fs.ErrInvalid
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		dig, e := Hash(ctx, f)
		if err = errors.Join(e, f.Close()); err != nil {
			return err
		}
		out = append(out, localEntry{name, p, dig})
		return nil
	})
	return out, err
}

// putIdentical is safe for overlapping attempts with identical expected bytes.
// It is not a storage lock against arbitrary external writers.
func (s *Storage) putIdentical(ctx context.Context, key string, e localEntry) error {
	r, err := s.Bucket.NewReader(ctx, key, nil)
	if err == nil {
		dig, e2 := Hash(ctx, r)
		if err = errors.Join(e2, r.Close()); err != nil {
			return err
		}
		if dig != e.digest {
			return fmt.Errorf("%w: %s", ocfl.ErrConflict, key)
		}
		return nil
	}
	if gcerrors.Code(err) != gcerrors.NotFound {
		return err
	}
	f, err := os.Open(e.path)
	if err != nil {
		return err
	}
	defer f.Close()
	w, err := s.Bucket.NewWriter(ctx, key, nil)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, &contextReader{ctx, f})
	return errors.Join(err, w.Close())
}

func (s *Storage) Publish(ctx context.Context, c ocfl.Created) error {
	object, err := s.Object(c.ObjectPath)
	if err != nil {
		return err
	}
	entries, err := localFiles(ctx, c.Directory)
	if err != nil {
		return err
	}
	expected := map[string]string{}
	for _, e := range entries {
		expected[e.name] = e.digest
	}
	existing, err := object.List(ctx)
	if err != nil {
		return err
	}
	for _, name := range existing {
		if _, ok := expected[name]; !ok {
			return fmt.Errorf("%w: unexpected key %s", ocfl.ErrConflict, name)
		}
	}
	rootFiles, err := localFiles(ctx, c.RootDirectory)
	if err != nil {
		return err
	}
	for _, e := range rootFiles {
		if strings.HasPrefix(e.name, c.ObjectPath+"/") {
			continue
		}
		if err = s.putIdentical(ctx, s.Prefix+"ocfl/"+e.name, e); err != nil {
			return err
		}
	}
	rank := func(name string) int {
		switch name {
		case "0=ocfl_object_1.1":
			return 3
		case "inventory.json.sha512":
			return 2
		case "inventory.json":
			return 1
		}
		return 0
	}
	slices.SortFunc(entries, func(a, b localEntry) int {
		if d := rank(a.name) - rank(b.name); d != 0 {
			return d
		}
		return strings.Compare(a.name, b.name)
	})
	for _, e := range entries {
		if err = s.putIdentical(ctx, object.Prefix+e.name, e); err != nil {
			return err
		}
	}
	// Compare every key and every byte, including control files, after transfer.
	return object.Check(ctx, expected)
}

func (o *Object) Check(ctx context.Context, expected map[string]string) error {
	names, err := o.List(ctx)
	if err != nil {
		return err
	}
	if len(names) != len(expected) {
		return fmt.Errorf("%w: object key set", ocfl.ErrConflict)
	}
	for _, name := range names {
		want, ok := expected[name]
		if !ok {
			return ocfl.ErrConflict
		}
		got, err := FileHash(ctx, o, name)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("%w: %s", ocfl.ErrConflict, name)
		}
	}
	return nil
}

// Clear is called only after workers are stopped. It never deletes the bucket.
func (s *Storage) Clear(ctx context.Context) error {
	for {
		it := s.Bucket.List(&blob.ListOptions{Prefix: s.Prefix})
		var keys []string
		for len(keys) < 1000 {
			item, err := it.Next(ctx)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return err
			}
			if !strings.HasPrefix(item.Key, s.Prefix) {
				return errors.New("listing escaped prefix")
			}
			keys = append(keys, item.Key)
		}
		if len(keys) == 0 {
			return nil
		}
		for _, key := range keys {
			if err := s.Bucket.Delete(ctx, key); err != nil {
				return err
			}
		}
	}
}
