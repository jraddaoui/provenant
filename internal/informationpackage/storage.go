// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package informationpackage

import (
	"context"
	"errors"
	"io"

	"gocloud.dev/blob"
	"gocloud.dev/gcerrors"
)

var ErrObjectNotFound = errors.New("object not found")

type (
	BlobReader interface {
		io.ReadCloser
		Size() int64
	}
	Store interface {
		NewWriter(context.Context, string) (io.WriteCloser, error)
		NewReader(context.Context, string) (BlobReader, error)
		Delete(context.Context, string) error
	}
)

type Bucket struct {
	Bucket *blob.Bucket
	Prefix string
}

func (b Bucket) NewWriter(ctx context.Context, key string) (io.WriteCloser, error) {
	return b.Bucket.NewWriter(ctx, b.Prefix+key, nil)
}

func (b Bucket) NewReader(ctx context.Context, key string) (BlobReader, error) {
	r, err := b.Bucket.NewReader(ctx, b.Prefix+key, nil)
	if gcerrors.Code(err) == gcerrors.NotFound {
		return nil, ErrObjectNotFound
	}
	return r, err
}

func (b Bucket) Delete(ctx context.Context, key string) error {
	err := b.Bucket.Delete(ctx, b.Prefix+key)
	if gcerrors.Code(err) == gcerrors.NotFound {
		return nil
	}
	return err
}
