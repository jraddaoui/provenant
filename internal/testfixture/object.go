// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
package testfixture

import (
	"crypto/sha512"
	"encoding/json"
	"fmt"
)

const ObjectID = "urn:uuid:52ae77ad-9ac9-4450-a28d-d6044d01f7f0"

// TwoVersions is deliberately independent of the selected OCFL implementation.
// v2 reuses and renames v1 content while replacing and deleting other files.
func TwoVersions() (map[string][]byte, string) {
	files := map[string][]byte{"0=ocfl_object_1.1": []byte("ocfl_object_1.1\n")}
	states := []map[string]string{
		{"same.txt": "same", "changed.txt": "before", "oldname.txt": "renamed", "deleted.txt": "gone"},
		{"same.txt": "same", "changed.txt": "after", "newname.txt": "renamed"},
	}
	manifest := map[string][]string{}
	versions := map[string]any{}
	last := ""
	for i, logical := range states {
		v := fmt.Sprintf("v%d", i+1)
		state := map[string][]string{}
		for name, value := range logical {
			dig := fmt.Sprintf("%x", sha512.Sum512([]byte(value)))
			state[dig] = append(state[dig], name)
			if _, exists := manifest[dig]; !exists {
				p := v + "/content/" + dig
				manifest[dig] = []string{p}
				files[p] = []byte(value)
			}
		}
		versions[v] = map[string]any{
			"created": fmt.Sprintf("2026-12-10T12:00:0%dZ", i),
			"state":   state,
			"message": "Synthetic version",
			"user": map[string]string{
				"name":    "Provenant fixture",
				"address": "https://github.com/jraddaoui/provenant",
			},
		}
		inv := map[string]any{
			"id":              ObjectID,
			"type":            "https://ocfl.io/1.1/spec/#inventory",
			"digestAlgorithm": "sha512",
			"head":            v,
			"manifest":        manifest,
			"versions":        versions,
		}
		raw, _ := json.Marshal(inv)
		last = fmt.Sprintf("%x", sha512.Sum512(raw))
		sidecar := []byte(last + " inventory.json\n")
		files[v+"/inventory.json"] = raw
		files[v+"/inventory.json.sha512"] = sidecar
		files["inventory.json"] = raw
		files["inventory.json.sha512"] = sidecar
	}
	return files, last
}
