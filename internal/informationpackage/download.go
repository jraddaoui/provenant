// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
package informationpackage

import (
	"archive/zip"
	"context"
	"crypto/sha512"
	"errors"
	"fmt"
	"io"
	"time"

	api "github.com/jraddaoui/provenant/internal/api/gen/information_packages"
	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/storage"
)

func (s *Service) ready(
	ctx context.Context,
	id string,
) (*persistence.InformationPackage, *storage.Object, ocfl.Object, error) {
	a, err := s.read(ctx, id)
	if err != nil {
		return nil, nil, nil, err
	}
	if a.Status != enums.StatusCompleted || a.ObjectPath == "" || a.InventoryDigest == "" {
		return nil, nil, nil, api.MakeNotReady(errors.New("OCFL files are available after successful completion"))
	}
	src, err := s.Storage.Object(a.ObjectPath)
	if err != nil {
		return nil, nil, nil, s.internalError("open object reference", err)
	}
	obj, err := s.OCFL.Read(ctx, src, a.InventoryDigest, a.ObjectID)
	if err != nil {
		return nil, nil, nil, s.internalError("read committed OCFL inventory", err)
	}
	return a, src, obj, nil
}

func (s *Service) Versions(ctx context.Context, p *api.VersionsPayload) ([]*api.OCFLVersion, error) {
	_, _, obj, err := s.ready(ctx, p.UUID)
	if err != nil {
		return nil, err
	}
	out := []*api.OCFLVersion{}
	for _, v := range obj.Versions() {
		out = append(out, &api.OCFLVersion{ID: v.ID, Created: v.Created.UTC().Format(time.RFC3339)})
	}
	return out, nil
}

func (s *Service) Download(ctx context.Context, p *api.DownloadPayload) (*api.DownloadResult, io.ReadCloser, error) {
	version, err := selectedVersion(p.Version)
	if err != nil {
		return nil, nil, err
	}
	if p.Path != nil && !storage.SafePath(*p.Path) {
		return nil, nil, api.MakeNotValid(errors.New("path must identify a relative file in the selected view"))
	}
	a, src, obj, err := s.ready(ctx, p.UUID)
	if err != nil {
		return nil, nil, err
	}
	listing, err := s.objectFiles(ctx, src, obj, version)
	if err != nil {
		return nil, nil, err
	}
	files := listing.files
	if p.Path != nil {
		for _, file := range files {
			if file.Name == *p.Path {
				return s.downloadFile(ctx, a, src, file)
			}
		}
		return nil, nil, api.MakeNotFound(errors.New("file not found in the selected view"))
	}
	base, suffix := "object/", "ocfl"
	if version != "" {
		base, suffix = "content/", version+"-content"
	}
	for i := range files {
		if err = s.pinFile(ctx, src, &files[i], a.InventoryDigest); err != nil {
			return nil, nil, err
		}
	}
	// Open each file before sending headers to catch absent content. Bytes are
	// read once more while streaming and compared against the pinned digest.
	for _, f := range files {
		if !storage.SafePath(f.Name) || !storage.SafePath(f.Path) {
			return nil, nil, api.MakeInternalError(errors.New("unsafe OCFL path"))
		}
		r, e := src.OpenFile(ctx, f.Path)
		if e != nil {
			return nil, nil, s.internalError("open export content", e)
		}
		if e = r.Close(); e != nil {
			return nil, nil, s.internalError("close export preflight", e)
		}
	}
	if _, err = s.OCFL.Read(ctx, src, a.InventoryDigest, a.ObjectID); err != nil {
		return nil, nil, api.MakeInternalError(err)
	}
	streamCtx, cancel := context.WithCancel(ctx)
	reader, writer := io.Pipe()
	go func() {
		err := streamZIP(
			streamCtx,
			writer,
			src,
			base,
			files,
			func() error { _, e := s.OCFL.Read(streamCtx, src, a.InventoryDigest, a.ObjectID); return e },
		)
		_ = writer.CloseWithError(err)
		cancel()
	}()
	return &api.DownloadResult{
		ContentType:        "application/zip",
		ContentDisposition: fmt.Sprintf(`attachment; filename="%s-%s.zip"`, a.UUID, suffix),
	}, &exportReader{
		PipeReader: reader,
		cancel:     cancel,
	}, nil
}

type exportReader struct {
	*io.PipeReader
	cancel context.CancelFunc
}

func (r *exportReader) Close() error { r.cancel(); return r.PipeReader.Close() }

func streamZIP(
	ctx context.Context,
	out io.Writer,
	src ocfl.ReadFS,
	base string,
	files []ocfl.File,
	check func() error,
) error {
	z := zip.NewWriter(out)
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		r, err := src.OpenFile(ctx, f.Path)
		if err != nil {
			return err
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: base + f.Name, Method: zip.Store})
		if err != nil {
			return errors.Join(err, r.Close())
		}
		h := sha512.New()
		_, err = io.Copy(io.MultiWriter(w, h), r)
		if err = errors.Join(err, r.Close(), ctx.Err()); err != nil {
			return err
		}
		if fmt.Sprintf("%x", h.Sum(nil)) != f.SHA512 {
			return fmt.Errorf("%w: export file %s", ocfl.ErrConflict, f.Name)
		}
	}
	if err := check(); err != nil {
		return err
	}
	// Do not write a central directory after a content/read/cancellation failure.
	return z.Close()
}

// VerifyPublished is the recovery check for create-only v1 objects. The pinned
// inventory, all content, both inventory copies and declaration must be present.
func (s *Service) VerifyPublished(ctx context.Context, a *persistence.InformationPackage) error {
	src, err := s.Storage.Object(a.ObjectPath)
	if err != nil {
		return err
	}
	obj, err := s.OCFL.Read(ctx, src, a.ExpectedDigest, a.ObjectID)
	if err != nil {
		return err
	}
	versions := obj.Versions()
	if len(versions) != 1 || versions[0].ID != "v1" {
		return ocfl.ErrConflict
	}
	expected := obj.Manifest()
	expected["inventory.json"] = a.ExpectedDigest
	expected["v1/inventory.json"] = a.ExpectedDigest
	for _, name := range []string{"inventory.json.sha512", "v1/inventory.json.sha512", "0=ocfl_object_1.1"} {
		data := []byte(a.ExpectedDigest + " inventory.json\n")
		if name == "0=ocfl_object_1.1" {
			data = []byte("ocfl_object_1.1\n")
		}
		// Sidecars allow conventional whitespace; read and verify their reference.
		r, e := src.OpenFile(ctx, name)
		if e != nil {
			return e
		}
		b, e := io.ReadAll(io.LimitReader(r, 1024))
		if e = errors.Join(e, r.Close()); e != nil {
			return e
		}
		if name == "0=ocfl_object_1.1" {
			if string(b) != string(data) {
				return ocfl.ErrConflict
			}
		} else {
			var dig, file string
			if _, e = fmt.Sscan(
				string(b),
				&dig,
				&file,
			); e != nil || dig != a.ExpectedDigest ||
				file != "inventory.json" {
				return ocfl.ErrConflict
			}
		}
		h := sha512.Sum512(b)
		expected[name] = fmt.Sprintf("%x", h)
	}
	return src.Check(ctx, expected)
}
