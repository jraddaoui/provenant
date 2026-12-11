// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
import { fireEvent, render, screen } from "@testing-library/vue";
import { expect, it } from "vitest";

import FileTree from "@/components/FileTree.vue";

it.each(["file", "directory"] as const)(
  "restricts selection to %s nodes while retaining directory navigation",
  async (selectionKind) => {
    const { emitted } = render(FileTree, {
      props: { root: "files", files: ["folder/data.txt"], selectionKind },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Expand all" }));
    const folder = screen.getByRole("treeitem", { name: "folder" });
    const file = screen.getByRole("treeitem", { name: "data.txt" });
    await fireEvent.click(selectionKind === "file" ? folder : file);
    expect(emitted()["update:modelValue"]).toBeUndefined();
    await fireEvent.click(screen.getByRole("button", { name: "Expand all" }));
    await fireEvent.click(
      screen.getByRole("treeitem", {
        name: selectionKind === "file" ? "data.txt" : "folder",
      }),
    );
    expect(emitted()["update:modelValue"]?.at(-1)).toMatchObject([
      { kind: selectionKind },
    ]);
  },
);

it("exposes relative file, directory and root selections without triggering actions", async () => {
  const { emitted, rerender } = render(FileTree, {
    props: { root: "files", files: ["folder/nested/data.txt"] },
  });
  await fireEvent.click(screen.getByRole("treeitem", { name: "files" }));
  expect(emitted()["update:modelValue"]?.at(-1)).toMatchObject([
    {
      kind: "directory",
      path: "",
    },
  ]);
  await fireEvent.click(screen.getByRole("button", { name: "Expand all" }));
  await fireEvent.click(screen.getByRole("treeitem", { name: "nested" }));
  expect(emitted()["update:modelValue"]?.at(-1)).toMatchObject([
    {
      kind: "directory",
      path: "folder/nested",
    },
  ]);
  await fireEvent.click(screen.getByRole("button", { name: "Expand all" }));
  await fireEvent.click(screen.getByRole("treeitem", { name: "data.txt" }));
  expect(emitted()["update:modelValue"]?.at(-1)).toMatchObject([
    {
      kind: "file",
      path: "folder/nested/data.txt",
    },
  ]);
  expect(screen.queryByRole("link")).toBeNull();
  await rerender({ root: "object", files: ["inventory.json"] });
  expect(emitted()["update:modelValue"]?.at(-1)).toEqual([undefined]);
  expect(screen.queryByRole("treeitem", { name: "data.txt" })).toBeNull();
});
