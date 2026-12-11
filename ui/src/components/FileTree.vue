<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
<script setup lang="ts">
import { TreeItem, TreeRoot } from "reka-ui";
import { computed, ref, watch } from "vue";

import IconChevron from "~icons/bi/chevron-right";
import IconFile from "~icons/bi/file-earmark";
import IconFolder from "~icons/bi/folder";
import IconFolderOpen from "~icons/bi/folder2-open";

import type { FileTreeNode } from "@/components/fileTree";

const props = defineProps<{
  root: string;
  files: string[];
  selectionKind?: FileTreeNode["kind"];
}>();
const selected = defineModel<FileTreeNode>();
const expanded = ref<string[]>([]);
const tree = computed(() => {
  const root: FileTreeNode = {
    name: props.root,
    path: "",
    kind: "directory",
    children: [],
  };
  const nodes = new Map<string, FileTreeNode>([[root.path, root]]);
  for (const file of props.files) {
    let parent = root;
    const parts = file.split("/");
    for (const [index, name] of parts.entries()) {
      const path = parent.path ? `${parent.path}/${name}` : name;
      let node = nodes.get(path);
      if (!node) {
        node = {
          name,
          path,
          kind: index < parts.length - 1 ? "directory" : "file",
        };
        if (index < parts.length - 1) node.children = [];
        nodes.set(path, node);
        parent.children?.push(node);
      }
      parent = node;
    }
  }
  const directories: string[] = [];
  for (const node of nodes.values()) {
    if (!node.children) continue;
    directories.push(node.path);
    node.children.sort(
      (a, b) =>
        Number(!!b.children) - Number(!!a.children) ||
        a.name.localeCompare(b.name),
    );
  }
  return { items: [root], directories };
});

watch(
  () => [props.root, props.files],
  () => {
    selected.value = undefined;
    expanded.value = [""];
  },
  { immediate: true },
);
</script>
<template>
  <div>
    <div class="d-flex flex-wrap align-items-center gap-2 mb-2">
      <div class="d-flex flex-wrap gap-2">
        <button
          type="button"
          class="btn btn-outline-secondary"
          @click="expanded = [...tree.directories]"
        >
          Expand all
        </button>
        <button
          type="button"
          class="btn btn-outline-secondary"
          @click="expanded = []"
        >
          Collapse all
        </button>
      </div>
      <slot name="actions" :selected="selected" />
    </div>
    <TreeRoot
      v-slot="{ flattenItems }"
      v-model="selected"
      v-model:expanded="expanded"
      :items="tree.items"
      :get-key="(item) => item.path"
      class="file-tree list-unstyled border rounded p-2 mb-2"
      aria-label="Package files"
    >
      <TreeItem
        v-for="item in flattenItems"
        :key="item._id"
        v-slot="{ isExpanded }"
        v-bind="item.bind"
        class="file-tree-item d-flex align-items-start gap-2 rounded py-1 pe-2"
        :style="{
          paddingInlineStart: `${(item.level - 1) * 1.25 + 0.25}rem`,
        }"
        :title="item.value.path"
        :class="{
          'text-body-secondary':
            selectionKind && item.value.kind !== selectionKind,
        }"
        @select="
          (event) => {
            if (selectionKind && item.value.kind !== selectionKind)
              event.preventDefault();
          }
        "
      >
        <span class="tree-toggle flex-shrink-0" aria-hidden="true"
          ><IconChevron
            v-if="item.hasChildren"
            :class="{ 'tree-chevron-open': isExpanded }"
        /></span>
        <component
          :is="
            item.hasChildren
              ? isExpanded
                ? IconFolderOpen
                : IconFolder
              : IconFile
          "
          class="tree-icon flex-shrink-0"
          aria-hidden="true"
        />
        <span class="file-name">{{ item.value.name }}</span>
      </TreeItem>
    </TreeRoot>
    <p class="small text-body-secondary mb-0">
      {{ files.length.toLocaleString() }} files<span v-if="selectionKind">
        |
        {{
          selectionKind === "directory"
            ? "Only directories can be selected"
            : "Only files can be selected"
        }}</span
      ><span v-if="!files.length"> | This view contains no files.</span
      ><span v-if="selected">
        | Selected:
        <code class="text-break">{{
          [root, selected.path].filter(Boolean).join("/")
        }}</code></span
      >
    </p>
  </div>
</template>
<style scoped>
.file-tree {
  max-height: 32rem;
  overflow: auto;
}
.file-tree-item {
  cursor: pointer;
  min-width: 0;
}
.file-tree-item:hover {
  background: var(--bs-tertiary-bg);
}
.file-tree-item[data-selected] {
  background: var(--bs-primary-bg-subtle);
}
.file-tree-item:focus-visible {
  outline: 2px solid var(--bs-primary);
  outline-offset: -2px;
}
.tree-toggle {
  width: 1rem;
}
.tree-icon {
  margin-top: 0.2rem;
}
.tree-chevron-open {
  transform: rotate(90deg);
}
.file-name {
  overflow-wrap: anywhere;
}
</style>
