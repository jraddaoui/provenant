// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package informationpackage

import (
	"context"
	"crypto/sha512"
	"errors"
	"fmt"
	"io"
	"mime"
	"path"
	"sync"

	api "github.com/jraddaoui/provenant/internal/api/gen/information_packages"
	"github.com/jraddaoui/provenant/internal/ocfl"
	"github.com/jraddaoui/provenant/internal/persistence"
	"github.com/jraddaoui/provenant/internal/storage"
)

// pinFile keeps ZIP and individual downloads on the same reference evidence.
// Payload digests come from the inventory. Other files are pinned to this read.
func (s *Service) pinFile(ctx context.Context, src *storage.Object, file *ocfl.File, inventoryDigest string) error {
	if file.SHA512 == "" {
		var err error
		file.SHA512, err = storage.FileHash(ctx, src, file.Path)
		if err != nil {
			return s.internalError("read OCFL control file", err)
		}
	}
	if file.Path == "inventory.json" && file.SHA512 != inventoryDigest {
		return api.MakeInternalError(ocfl.ErrConflict)
	}
	return nil
}

func (s *Service) downloadFile(
	ctx context.Context,
	a *persistence.InformationPackage,
	src *storage.Object,
	file ocfl.File,
) (*api.DownloadResult, io.ReadCloser, error) {
	if err := s.pinFile(ctx, src, &file, a.InventoryDigest); err != nil {
		return nil, nil, err
	}
	streamCtx, cancel := context.WithCancel(ctx)
	r, err := src.OpenFile(streamCtx, file.Path)
	if err != nil {
		cancel()
		return nil, nil, s.internalError("open download file", err)
	}
	reader, writer := io.Pipe()
	go func() {
		err := streamFile(streamCtx, writer, r, file.SHA512, func() error {
			_, err := s.OCFL.Read(streamCtx, src, a.InventoryDigest, a.ObjectID)
			return err
		})
		_ = writer.CloseWithError(err)
		cancel()
	}()
	return &api.DownloadResult{
		ContentType:        "application/octet-stream",
		ContentDisposition: mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(file.Name)}),
	}, &exportReader{PipeReader: reader, cancel: cancel}, nil
}

// streamFile withholds the last chunk until the digest and pinned inventory
// checks succeed. A failed transfer cannot finish a complete file response.
// Memory stays bounded; no temporary download or full-file buffer is needed.
func streamFile(ctx context.Context, out io.Writer, src io.ReadCloser, expected string, check func() error) error {
	closeReader := sync.OnceValue(src.Close)
	defer func() { _ = closeReader() }()
	h := sha512.New()
	buffer, pending := make([]byte, 32*1024), make([]byte, 32*1024)
	pendingSize := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := src.Read(buffer)
		if n > 0 {
			_, _ = h.Write(buffer[:n])
			if pendingSize > 0 {
				if _, e := out.Write(pending[:pendingSize]); e != nil {
					return e
				}
			}
			buffer, pending = pending, buffer
			pendingSize = n
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	if err := errors.Join(closeReader(), ctx.Err()); err != nil {
		return err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != expected {
		return ocfl.ErrConflict
	}
	if err := errors.Join(check(), ctx.Err()); err != nil {
		return err
	}
	_, err := out.Write(pending[:pendingSize])
	return err
}
