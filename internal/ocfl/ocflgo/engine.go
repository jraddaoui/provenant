// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

// Package ocflgo contains the only OCFL library dependency.
package ocflgo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	lib "github.com/srerickson/ocfl-go"
	"github.com/srerickson/ocfl-go/digest"
	"github.com/srerickson/ocfl-go/extension"
	"github.com/srerickson/ocfl-go/fs/local"
	"github.com/srerickson/ocfl-go/stage"

	"github.com/jraddaoui/provenant/internal/ocfl"
)

type Engine struct{}

// Store each new digest once under a deterministic original logical path.
// All logical names remain in the inventory when identical bytes share storage.
func originalContentPaths(paths []string) []string {
	return []string{slices.Min(paths)}
}

func (Engine) Create(ctx context.Context, r ocfl.CreateRequest) (ocfl.Created, error) {
	var result ocfl.Created
	if r.ID == "" || r.Agent == "" || r.Created.IsZero() {
		return result, errors.New("missing stable creation inputs")
	}
	// Every attempt owns fresh local output, even when a prior attempt lost its response.
	rootDir, err := os.MkdirTemp(r.Workspace, "ocfl-")
	if err != nil {
		return result, err
	}
	dst, err := local.NewFS(rootDir)
	if err != nil {
		return result, err
	}
	root, err := lib.NewRoot(
		ctx,
		dst,
		".",
		lib.InitRoot(
			lib.Spec("1.1"),
			"SHA-256 of object ID; three 3-character tuples and full hash leaf",
			extension.Ext0004(),
		),
	)
	if err != nil {
		return result, err
	}
	update, obj, err := root.NewObjectUpdate(
		ctx,
		r.ID,
		lib.NewUpdateWithDigestAlgorithm(digest.SHA512),
		lib.NewUpdateWithExpectedBase(""),
		lib.NewUpdateWithExpectedHead(1),
	)
	if err != nil {
		return result, err
	}
	src, err := local.NewFS(r.Source)
	if err != nil {
		return result, err
	}
	content := new(stage.FileContentMap)
	if err = stage.FS(ctx, update, content, src, ".", ".", stage.WithHidden()); err != nil {
		return result, err
	}
	err = update.Finalize(
		"Create information package",
		lib.User{Name: r.Agent, Address: "https://github.com/jraddaoui/provenant"},
		lib.FinalizeWithVersionCreated(r.Created),
		lib.FinalizeWithOCFLSpec(lib.Spec("1.1")),
		lib.FinalizeWithContentPathFunc(originalContentPaths),
	)
	if err != nil {
		return result, err
	}
	obj, err = update.Apply(ctx, dst, obj.Path(), content)
	if err != nil {
		return result, err
	}
	return ocfl.Created{
		Directory:       filepath.Join(rootDir, filepath.FromSlash(obj.Path())),
		RootDirectory:   rootDir,
		ObjectPath:      obj.Path(),
		ID:              r.ID,
		Version:         obj.Head().String(),
		InventoryDigest: obj.InventoryDigest(),
	}, nil
}

func (Engine) Read(ctx context.Context, src ocfl.ReadFS, expected, id string) (ocfl.Object, error) {
	obj, err := lib.NewObject(ctx, src, ".", lib.ObjectMustExist())
	if err != nil {
		return nil, err
	}
	if expected == "" || obj.InventoryDigest() != expected || obj.ID() != id || obj.DigestAlgorithm() != digest.SHA512 {
		return nil, ocfl.ErrConflict
	}
	// Inventory validity alone does not establish a complete object hierarchy.
	declaration, err := src.OpenFile(ctx, "0=ocfl_object_1.1")
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(declaration, 64))
	err = errors.Join(err, declaration.Close())
	if err != nil {
		return nil, err
	}
	if string(b) != "ocfl_object_1.1\n" {
		return nil, ocfl.ErrConflict
	}
	for n := 1; n <= obj.Head().Num(); n++ {
		dir := obj.Version(n).VNum().String()
		inv, err := lib.ReadInventory(ctx, src, dir)
		if err != nil {
			return nil, err
		}
		if err = inv.ValidateSidecar(ctx, src, dir); err != nil {
			return nil, err
		}
		if inv.ID != id || inv.Head.String() != dir {
			return nil, ocfl.ErrConflict
		}
		if n == obj.Head().Num() && inv.Digest() != expected {
			return nil, ocfl.ErrConflict
		}
	}
	return &view{obj: obj}, nil
}

type view struct{ obj *lib.Object }

func (v *view) Versions() []ocfl.Version {
	out := make([]ocfl.Version, 0, v.obj.Head().Num())
	for n := v.obj.Head().Num(); n >= 1; n-- {
		x := v.obj.Version(n)
		out = append(out, ocfl.Version{ID: x.VNum().String(), Created: x.Created()})
	}
	return out
}

func (v *view) number(version string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(version, "v"))
	if err != nil || n < 1 || n > v.obj.Head().Num() || v.obj.Version(n).VNum().String() != version {
		return 0, ocfl.ErrVersion
	}
	return n, nil
}

func (v *view) OpenVersion(ctx context.Context, version string) (fs.FS, error) {
	n, err := v.number(version)
	if err != nil {
		return nil, err
	}
	return v.obj.VersionFS(ctx, n)
}

func (v *view) Files(version string) ([]ocfl.File, error) {
	n, err := v.number(version)
	if err != nil {
		return nil, err
	}
	out := []ocfl.File{}
	manifest := v.obj.Manifest()
	for dig, names := range v.obj.Version(n).State() {
		physical := manifest[dig]
		if len(physical) == 0 {
			return nil, fmt.Errorf("missing content for %s", dig)
		}
		for _, name := range names {
			out = append(out, ocfl.File{Name: name, Path: physical[0], SHA512: dig})
		}
	}
	slices.SortFunc(out, func(a, b ocfl.File) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (v *view) Manifest() map[string]string {
	out := map[string]string{}
	for dig, paths := range v.obj.Manifest() {
		for _, p := range paths {
			out[p] = dig
		}
	}
	return out
}

type localReader struct{ root string }

func (r localReader) OpenFile(ctx context.Context, name string) (fs.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !fs.ValidPath(name) {
		return nil, fs.ErrInvalid
	}
	return os.Open(filepath.Join(r.root, filepath.FromSlash(name)))
}
