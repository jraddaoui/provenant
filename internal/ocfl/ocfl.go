// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

// Package ocfl defines application-owned creation and read contracts.
package ocfl

import (
	"context"
	"errors"
	"io/fs"
	"time"
)

var (
	ErrConflict = errors.New("OCFL reference or content conflict")
	ErrVersion  = errors.New("unknown OCFL version")
)

type CreateRequest struct {
	Source, Workspace, ID, Agent string
	Created                      time.Time
}
type Created struct {
	Directory, RootDirectory, ObjectPath, ID, Version, InventoryDigest string
}
type (
	Version struct {
		ID      string
		Created time.Time
	}
	File   struct{ Name, Path, SHA512 string }
	ReadFS interface {
		OpenFile(context.Context, string) (fs.File, error)
	}
	Creator interface {
		Create(context.Context, CreateRequest) (Created, error)
	}
	Reader interface {
		Read(context.Context, ReadFS, string, string) (Object, error)
	}
	Object interface {
		Versions() []Version
		OpenVersion(context.Context, string) (fs.FS, error)
		Files(string) ([]File, error)
		Manifest() map[string]string
	}
)
