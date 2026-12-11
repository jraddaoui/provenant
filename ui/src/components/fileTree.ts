// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

export interface FileTreeNode {
  name: string;
  // Relative to the represented files, without the display root. Root is "".
  path: string;
  kind: "file" | "directory";
  children?: FileTreeNode[];
}
