// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package ocfl

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type ChangeKind string

const (
	AddObject    ChangeKind = "add-object"
	AddMetadata  ChangeKind = "add-metadata"
	EditMetadata ChangeKind = "edit-metadata"
	ModifyObject ChangeKind = "modify-object"
)

func (k ChangeKind) Addition() bool { return k == AddObject || k == AddMetadata }
func (k ChangeKind) Valid() bool    { return k.Addition() || k == EditMetadata || k == ModifyObject }

func (k ChangeKind) Message() string {
	switch k {
	case AddObject:
		return "Add a new preservation object"
	case AddMetadata:
		return "Add a new metadata file"
	case EditMetadata:
		return "Edit a metadata file"
	case ModifyObject:
		return "Modify a preservation object"
	default:
		return "Update information package"
	}
}

type Change struct {
	Kind  ChangeKind
	Path  string
	Names []string
}

func ValidName(name string) bool {
	if name == "." || !fs.ValidPath(name) || len(name) > 255 || !utf8.ValidString(name) ||
		strings.ContainsAny(name, "/\\:") {
		return false
	}
	return !strings.ContainsFunc(name, unicode.IsControl)
}

// Validate allows new or existing logical directories for additions and existing
// files for replacements. Reject unsafe paths before any joining or cleaning.
func (c Change) Validate(files []File) error {
	if !c.Kind.Valid() || len(c.Names) != 1 {
		return fmt.Errorf("choose an update type and exactly one file")
	}
	paths, dirs := map[string]bool{}, map[string]bool{"": true}
	for _, f := range files {
		paths[f.Name] = true
		for p := path.Dir(f.Name); p != "."; p = path.Dir(p) {
			dirs[p] = true
		}
	}
	if c.Kind.Addition() {
		if c.Path != "" {
			for part := range strings.SplitSeq(c.Path, "/") {
				if !ValidName(part) {
					return fmt.Errorf(
						"directory path must contain ordinary names separated by /, without empty, . or .. components",
					)
				}
			}
			for p := c.Path; p != "."; p = path.Dir(p) {
				if paths[p] {
					return fmt.Errorf("directory path %q conflicts with existing file %q", c.Path, p)
				}
			}
		}
	} else if !paths[c.Path] || len(c.Names) != 1 || c.Names[0] != path.Base(c.Path) {
		return fmt.Errorf("choose an existing file and upload one replacement using its original filename")
	}
	seen := map[string]bool{}
	for _, name := range c.Names {
		if !ValidName(name) || seen[name] {
			return fmt.Errorf("invalid or duplicate filename %q", name)
		}
		seen[name] = true
		if c.Kind.Addition() {
			dst := path.Join(c.Path, name)
			if paths[dst] || dirs[dst] {
				return fmt.Errorf("destination %q already exists", dst)
			}
		}
	}
	return nil
}

func NextVersion(base string) (string, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(base, "v"))
	if err != nil || n < 1 || n >= 999999999 || base != fmt.Sprintf("v%d", n) {
		return "", ErrVersion
	}
	return fmt.Sprintf("v%d", n+1), nil
}

type UpdateRequest struct {
	Directory, Source, ID, ObjectPath, BaseVersion, BaseDigest, Agent string
	Created                                                           time.Time
	Change                                                            Change
}

type Updater interface {
	Update(context.Context, UpdateRequest) (Created, error)
}
