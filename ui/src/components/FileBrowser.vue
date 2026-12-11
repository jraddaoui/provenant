<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
import { prettierBytes } from "@transloadit/prettier-bytes";
import { computed, onBeforeUnmount, ref, useId, watch } from "vue";

import { client, errorMessage, getPath } from "@/client";
import FileTree from "@/components/FileTree.vue";
import type { FileTreeNode } from "@/components/fileTree";
import type { FilesResponseBody, OCFLVersion } from "@/openapi-generator";

const props = defineProps<{ uuid: string; status: string }>();
const selectID = useId();
const versions = ref<OCFLVersion[]>([]);
const version = ref("");
const listing = ref<FilesResponseBody | null>(null);
const versionsLoading = ref(false);
const filesLoading = ref(false);
const versionsError = ref("");
const filesError = ref("");
const selected = ref<FileTreeNode>();
let versionsRequest = 0;
let filesRequest = 0;
let versionsController: AbortController | undefined;
let filesController: AbortController | undefined;

const downloadURL = computed(
  () =>
    `${getPath()}/information-packages/${encodeURIComponent(props.uuid)}/download${version.value ? `?version=${encodeURIComponent(version.value)}` : ""}`,
);

const fileDownloadURL = computed(() => {
  if (selected.value?.kind !== "file") return undefined;
  const query = new URLSearchParams();
  if (version.value) query.set("version", version.value);
  query.set("path", selected.value.path);
  return `${getPath()}/information-packages/${encodeURIComponent(props.uuid)}/download?${query}`;
});

async function loadFiles() {
  const current = ++filesRequest;
  filesController?.abort();
  filesController = new AbortController();
  listing.value = null;
  selected.value = undefined;
  filesError.value = "";
  filesLoading.value = true;
  try {
    const result = await client.informationPackagesFiles(
      { uuid: props.uuid, version: version.value || undefined },
      { signal: filesController.signal },
    );
    if (current !== filesRequest) return;
    listing.value = result;
  } catch (cause) {
    const message = await errorMessage(cause);
    if (current === filesRequest) filesError.value = message;
  } finally {
    if (current === filesRequest) filesLoading.value = false;
  }
}

async function loadVersions() {
  const current = ++versionsRequest;
  versionsController?.abort();
  filesController?.abort();
  filesRequest++;
  versions.value = [];
  listing.value = null;
  selected.value = undefined;
  versionsError.value = filesError.value = "";
  versionsLoading.value = filesLoading.value = false;
  if (props.status !== "completed") return;
  versionsController = new AbortController();
  versionsLoading.value = true;
  try {
    const result = await client.informationPackagesVersions(
      { uuid: props.uuid },
      { signal: versionsController.signal },
    );
    if (current !== versionsRequest) return;
    versions.value = result;
    if (!result.length) {
      versionsError.value = "No OCFL versions are available.";
      return;
    }
    version.value = result[0]!.id;
    void loadFiles();
  } catch (cause) {
    const message = await errorMessage(cause);
    if (current === versionsRequest) versionsError.value = message;
  } finally {
    if (current === versionsRequest) versionsLoading.value = false;
  }
}

watch(() => [props.uuid, props.status], loadVersions, { immediate: true });
onBeforeUnmount(() => {
  versionsRequest++;
  filesRequest++;
  versionsController?.abort();
  filesController?.abort();
});
</script>

<template>
  <section class="border rounded p-3 p-md-4 my-4" aria-label="File browser">
    <h2 class="h4 mb-3">File browser</h2>
    <p v-if="status !== 'completed'" class="text-body-secondary mb-0">
      Files are available after successful completion.
    </p>
    <template v-else>
      <div class="d-flex flex-wrap gap-3 align-items-end mb-3">
        <div class="browser-selector">
          <label :for="selectID" class="form-label">Browse</label>
          <select
            :id="selectID"
            v-model="version"
            class="form-select"
            :disabled="versionsLoading || !!versionsError || !versions.length"
            @change="loadFiles"
          >
            <option value="">Full information package (OCFL)</option>
            <option v-for="item in versions" :key="item.id" :value="item.id">
              Version {{ item.id.slice(1) }} content
            </option>
          </select>
        </div>
        <a
          v-if="listing"
          :href="downloadURL"
          class="btn btn-outline-primary ms-md-auto"
          download
          >Download this view</a
        >
      </div>
      <p class="small text-body-secondary">
        {{
          version
            ? "Logical files in this version, including content reused from earlier versions."
            : "Stored information package structure, including OCFL inventories, content and all version history."
        }}
        Relative file paths match the selected ZIP download.
      </p>
      <p v-if="versionsLoading || filesLoading" role="status">
        Loading {{ versionsLoading ? "versions" : "files" }}...
      </p>
      <div
        v-else-if="versionsError || filesError"
        class="alert alert-danger"
        role="alert"
      >
        {{ versionsError || filesError }}
        <button
          type="button"
          class="btn btn-sm btn-outline-danger ms-2"
          @click="versionsError ? loadVersions() : loadFiles()"
        >
          Retry {{ versionsError ? "versions" : "files" }}
        </button>
      </div>
      <template v-else-if="listing">
        <p class="small text-body-secondary">
          {{ version ? "Selected version size" : "Stored package size" }}:
          <span :title="`${listing.size.toLocaleString()} bytes`">{{
            prettierBytes(listing.size)
          }}</span>
        </p>
        <FileTree
          v-model="selected"
          :root="version ? 'content' : listing.root"
          :files="listing.files"
        >
          <template #actions>
            <a
              v-if="selected?.kind === 'file'"
              :href="fileDownloadURL"
              class="btn btn-outline-primary ms-sm-auto"
              download
              >Download selected file</a
            >
            <span v-else class="small text-body-secondary ms-sm-auto"
              >Select a file to download it.</span
            >
          </template>
        </FileTree>
      </template>
    </template>
  </section>
</template>

<style scoped>
.browser-selector {
  flex: 1 1 14rem;
  max-width: 24rem;
}
</style>
