// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package informationpackage

import (
	"context"
	"errors"
	"maps"
	"math"
	"path"
	"regexp"
	"slices"

	api "github.com/jraddaoui/provenant/internal/api/gen/information_packages"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/storage"
)

var versionPattern = regexp.MustCompile(`^v[1-9][0-9]*$`)

type objectListing struct {
	files []ocfl.File
	size  int64
}

func selectedVersion(selector *string) (string, error) {
	if selector == nil {
		return "", nil
	}
	if !versionPattern.MatchString(*selector) {
		return "", api.MakeNotValid(errors.New("version must be a concrete identifier such as v1"))
	}
	return *selector, nil
}

// objectFiles is shared by browsing and export. Logical paths come from the
// OCFL adapter; physical paths include control and extension files in storage.
// Listing checks presence, not payload fixity. Exports verify bytes separately.
func (s *Service) objectFiles(
	ctx context.Context,
	src *storage.Object,
	obj ocfl.Object,
	version string,
) (*objectListing, error) {
	files := []ocfl.File{}
	if version != "" {
		var err error
		files, err = obj.Files(version)
		if errors.Is(err, ocfl.ErrVersion) {
			return nil, api.MakeNotFound(errors.New("OCFL version not found"))
		}
		if err != nil {
			return nil, s.internalError("resolve OCFL version files", err)
		}
	}
	sizes, err := src.FileSizes(ctx)
	if err != nil {
		return nil, s.internalError("list OCFL files", err)
	}
	if version == "" {
		manifest := obj.Manifest()
		for name := range manifest {
			if _, present := sizes[name]; !present {
				return nil, api.MakeInternalError(errors.New("OCFL content is missing"))
			}
		}
		for _, name := range slices.Sorted(maps.Keys(sizes)) {
			files = append(files, ocfl.File{Name: name, Path: name, SHA512: manifest[name]})
		}
	}
	listing := &objectListing{files: files}
	logical := make(map[string]bool, len(files))
	for _, file := range files {
		if !storage.SafePath(file.Name) || !storage.SafePath(file.Path) {
			return nil, api.MakeInternalError(errors.New("unsafe OCFL path"))
		}
		size, present := sizes[file.Path]
		if !present {
			return nil, api.MakeInternalError(errors.New("OCFL content is missing"))
		}
		if size > math.MaxInt64-listing.size {
			return nil, api.MakeInternalError(errors.New("OCFL view size exceeds supported range"))
		}
		// Count each logical path, even when multiple paths share stored bytes.
		listing.size += size
		logical[file.Name] = true
	}
	for _, file := range files {
		for parent := path.Dir(file.Name); parent != "."; parent = path.Dir(parent) {
			if logical[parent] {
				return nil, api.MakeInternalError(errors.New("OCFL file/directory collision"))
			}
		}
	}
	return listing, nil
}

func (s *Service) Files(ctx context.Context, p *api.FilesPayload) (*api.FilesResult, error) {
	version, err := selectedVersion(p.Version)
	if err != nil {
		return nil, err
	}
	a, src, obj, err := s.ready(ctx, p.UUID)
	if err != nil {
		return nil, err
	}
	listing, err := s.objectFiles(ctx, src, obj, version)
	if err != nil {
		return nil, err
	}
	if _, err = s.OCFL.Read(ctx, src, a.InventoryDigest, a.ObjectID); err != nil {
		return nil, s.internalError("recheck committed OCFL inventory", err)
	}
	result := &api.FilesResult{Root: "object", Files: make([]string, 0, len(listing.files)), Size: listing.size}
	if version != "" {
		result.Root = "content"
	}
	for _, file := range listing.files {
		result.Files = append(result.Files, file.Name)
	}
	return result, nil
}
