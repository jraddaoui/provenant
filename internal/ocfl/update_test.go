// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package ocfl

import (
	"strings"
	"testing"
)

func TestChangeValidatesLocationsAndPreservesOtherPaths(t *testing.T) {
	files := []File{{Name: "chapters/one.txt"}, {Name: "metadata/description.md"}}
	for _, kind := range []ChangeKind{AddObject, AddMetadata} {
		for _, target := range []string{"", "chapters", "metadata", "new-directory", "chapters/new/nested", "new/nested", "caf\u00e9 +%#?"} {
			if err := (Change{Kind: kind, Path: target, Names: []string{"new.unknown"}}).Validate(files); err != nil {
				t.Fatalf("%s %q: %v", kind, target, err)
			}
		}
		for _, change := range []Change{
			{Kind: kind, Path: "chapters/one.txt", Names: []string{"new.bin"}},
			{Kind: kind, Path: "chapters/one.txt/nested", Names: []string{"new.bin"}},
			{Kind: kind, Path: "chapters", Names: []string{"one.txt"}},
			{Kind: kind, Path: "", Names: []string{"chapters"}},
			{Kind: kind, Path: "", Names: []string{"a", "a"}},
			{Kind: kind, Path: "", Names: []string{"a", "b"}},
			{Kind: kind, Path: "", Names: []string{"../outside"}},
			{Kind: kind, Path: "", Names: []string{"nested/new.bin"}},
			{Kind: kind, Path: "", Names: nil},
		} {
			if err := change.Validate(files); err == nil {
				t.Fatalf("accepted invalid addition: %+v", change)
			}
		}
	}
	for _, kind := range []ChangeKind{EditMetadata, ModifyObject} {
		if err := (Change{Kind: kind, Path: "chapters/one.txt", Names: []string{"one.txt"}}).Validate(
			files,
		); err != nil {
			t.Fatal(err)
		}
		for _, change := range []Change{
			{Kind: kind, Path: "chapters", Names: []string{"chapters"}},
			{Kind: kind, Path: "missing.txt", Names: []string{"missing.txt"}},
			{Kind: kind, Path: "chapters/one.txt", Names: []string{"wrong.txt"}},
			{Kind: kind, Path: "chapters/one.txt", Names: []string{"one.txt", "two.txt"}},
		} {
			if err := change.Validate(files); err == nil {
				t.Fatalf("accepted invalid replacement: %+v", change)
			}
		}
	}
	if err := (Change{Kind: "unknown", Names: []string{"a"}}).Validate(files); err == nil {
		t.Fatal("accepted unknown change")
	}
}

func TestAdditionRejectsUnsafeDirectories(t *testing.T) {
	for _, kind := range []ChangeKind{AddObject, AddMetadata} {
		for _, target := range []string{
			".", "..", "../..", "../outside", "nested/../../outside", "nested/../other", "nested/./other",
			"/absolute", "//host/share", "nested//other", "nested/", `nested\child`, `C:\outside`, "C:/outside",
			"bad\x00name", "bad\nname", "bad\u0085name", "bad\xffname", strings.Repeat("a", 256),
		} {
			t.Run(string(kind)+"/"+target, func(t *testing.T) {
				if err := (Change{Kind: kind, Path: target, Names: []string{"new.txt"}}).Validate(nil); err == nil {
					t.Fatalf("accepted unsafe directory %q", target)
				}
			})
		}
	}
}
