// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package ocflgo

import (
	"context"
	"errors"
	"path"
	"strconv"
	"strings"

	lib "github.com/srerickson/ocfl-go"
	"github.com/srerickson/ocfl-go/digest"
	"github.com/srerickson/ocfl-go/fs/local"
	"github.com/srerickson/ocfl-go/stage"

	"github.com/jraddaoui/provenant/internal/ocfl"
)

func (e Engine) Update(ctx context.Context, r ocfl.UpdateRequest) (ocfl.Created, error) {
	var result ocfl.Created
	if r.Created.IsZero() || r.Agent == "" {
		return result, errors.New("missing stable update inputs")
	}
	next, err := ocfl.NextVersion(r.BaseVersion)
	if err != nil {
		return result, err
	}
	view, err := e.Read(ctx, localReader{r.Directory}, r.BaseDigest, r.ID)
	if err != nil {
		return result, err
	}
	if view.Versions()[0].ID != r.BaseVersion {
		return result, ocfl.ErrConflict
	}
	files, err := view.Files(r.BaseVersion)
	if err != nil {
		return result, err
	}
	if err := r.Change.Validate(files); err != nil {
		return result, err
	}
	dst, err := local.NewFS(r.Directory)
	if err != nil {
		return result, err
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(next, "v"))
	update, _, err := lib.NewObjectUpdate(
		ctx,
		dst,
		".",
		r.ID,
		lib.NewUpdateMustExist(),
		lib.NewUpdateWithDigestAlgorithm(digest.SHA512),
		lib.NewUpdateWithExpectedBase(r.BaseDigest),
		lib.NewUpdateWithExpectedHead(n),
	)
	if err != nil {
		return result, err
	}
	src, err := local.NewFS(r.Source)
	if err != nil {
		return result, err
	}
	content := new(stage.FileContentMap)
	for _, name := range r.Change.Names {
		target := r.Change.Path
		if r.Change.Kind.Addition() {
			target = path.Join(target, name)
		}
		if err := stage.File(ctx, update, content, src, name, target); err != nil {
			return result, err
		}
	}
	if update.NewState().Eq(update.BaseState()) {
		// Staging hashes the uploaded bytes. Return the verified base reference
		// without finalizing an inventory or creating a version directory.
		return ocfl.Created{
			Directory: r.Directory, ObjectPath: r.ObjectPath, ID: r.ID,
			Version: r.BaseVersion, InventoryDigest: r.BaseDigest,
		}, nil
	}
	err = update.Finalize(
		r.Change.Kind.Message(),
		lib.User{Name: r.Agent, Address: "https://github.com/jraddaoui/provenant"},
		lib.FinalizeWithVersionCreated(r.Created),
		lib.FinalizeWithOCFLSpec(lib.Spec("1.1")),
		lib.FinalizeWithContentPathFunc(originalContentPaths),
	)
	if err != nil {
		return result, err
	}
	obj, err := update.Apply(ctx, dst, ".", content)
	if err != nil {
		return result, err
	}
	return ocfl.Created{
		Directory:       r.Directory,
		ObjectPath:      r.ObjectPath,
		ID:              r.ID,
		Version:         obj.Head().String(),
		InventoryDigest: obj.InventoryDigest(),
	}, nil
}
