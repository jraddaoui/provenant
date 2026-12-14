<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId, watch } from "vue";

import { client, errorMessage, getPath } from "@/client";
import FileTree from "@/components/FileTree.vue";
import UpdateUpload from "@/components/UpdateUpload.vue";
import type { FileTreeNode } from "@/components/fileTree";
import type { FilesResponseBody } from "@/openapi-generator";
import { type UpdateKind, isAddition } from "@/upload";

const props = defineProps<{ uuid: string; name: string; version: string }>();
const emit = defineEmits<{ cancel: []; accepted: [uuid: string] }>();
const id = useId();
const steps = [
  "Define the update type",
  "Locate the change",
  "Make your updates",
];
const choices: {
  kind: UpdateKind;
  title: string;
  description: string;
  action: string;
  label: string;
}[] = [
  {
    kind: "add-object",
    title: "Add a new preservation object",
    description: "Add one file to the information package's content data.",
    action: "Add the new preservation object",
    label: "Add preservation object",
  },
  {
    kind: "add-metadata",
    title: "Add a new metadata file",
    description:
      "Add descriptive or technical metadata to the information package.",
    action: "Add the new metadata file",
    label: "Add metadata file",
  },
  {
    kind: "edit-metadata",
    title: "Edit a metadata file",
    description:
      "Download, edit locally, and replace an existing metadata file.",
    action: "Replace the existing metadata file",
    label: "Edit metadata file",
  },
  {
    kind: "modify-object",
    title: "Modify a preservation object",
    description: "Replace an existing content file with an updated version.",
    action: "Replace the preservation object",
    label: "Modify preservation object",
  },
];
const step = ref(1);
const kind = ref<UpdateKind>("add-object");
const choice = computed(() =>
  choices.find((item) => item.kind === kind.value)!,
);
const addition = computed(() => isAddition(kind.value));
const currentVersion = computed(() => props.version.slice(1));
const nextVersion = computed(() => Number(currentVersion.value) + 1);
const selected = ref<FileTreeNode>();
const uploadPath = ref("");
const contentPath = (path: string) =>
  ["content", path].filter(Boolean).join("/");
const displayPath = computed(() =>
  addition.value
    ? uploadPath.value
    : selected.value
      ? contentPath(selected.value.path)
      : "",
);
const logicalPath = computed(() =>
  addition.value
    ? uploadPath.value === "content"
      ? ""
      : uploadPath.value.slice("content/".length)
    : (selected.value?.path ?? ""),
);
const listing = ref<FilesResponseBody>();
const loading = ref(false);
const error = ref("");
const busy = ref(false);
const fileName = ref("");
const uploader = ref<InstanceType<typeof UpdateUpload>>();
let request = 0;
let controller: AbortController | undefined;
const pathError = computed(() => {
  if (!addition.value || !uploadPath.value) return "";
  if (
    uploadPath.value !== "content" &&
    !uploadPath.value.startsWith("content/")
  ) {
    return "Start the path with content, for example content/new-directory.";
  }
  if (
    uploadPath.value !== "content" &&
    logicalPath.value.split("/").some(
      (part) =>
        !part ||
        part === "." ||
        part === ".." ||
        /[\\:]/.test(part) ||
        new TextEncoder().encode(part).length > 255 ||
        Array.from(part).some((char) => {
          const code = char.charCodeAt(0);
          return code < 32 || (code >= 127 && code <= 159);
        }),
    )
  ) {
    return "Use directory names separated by /, without empty, . or .. components, backslashes, colons or control characters. Each name must fit in 255 bytes.";
  }
  if (
    listing.value?.files.some(
      (file) =>
        logicalPath.value === file || logicalPath.value.startsWith(`${file}/`),
    )
  ) {
    return "The directory path conflicts with an existing file.";
  }
  return "";
});
const validSelection = computed(() =>
  addition.value
    ? !!uploadPath.value && !pathError.value
    : selected.value?.kind === "file",
);
const destination = computed(() =>
  addition.value
    ? [displayPath.value, fileName.value || "your-file"]
        .filter(Boolean)
        .join("/")
    : displayPath.value,
);
const downloadURL = computed(
  () =>
    `${getPath()}/information-packages/${encodeURIComponent(props.uuid)}/download?${new URLSearchParams({ version: props.version, path: selected.value?.path ?? "" })}`,
);
const locationQuestion = computed(
  () =>
    ({
      "add-object": "Where should we put the new object?",
      "add-metadata": "Where should we put the new metadata?",
      "edit-metadata": "Which metadata file do you want to edit?",
      "modify-object": "Which preservation object do you want to modify?",
    })[kind.value],
);

async function loadFiles() {
  const current = ++request;
  controller?.abort();
  controller = new AbortController();
  listing.value = undefined;
  selected.value = undefined;
  uploadPath.value = "";
  error.value = "";
  loading.value = true;
  try {
    const result = await client.informationPackagesFiles(
      { uuid: props.uuid, version: props.version },
      { signal: controller.signal },
    );
    if (current === request) listing.value = result;
  } catch (cause) {
    const message = await errorMessage(cause);
    if (current === request) error.value = message;
  } finally {
    if (current === request) loading.value = false;
  }
}
watch(
  () => [props.uuid, props.version],
  () => {
    step.value = 1;
    void loadFiles();
  },
  { immediate: true },
);
watch(kind, () => {
  selected.value = undefined;
  uploadPath.value = "";
  fileName.value = "";
});
watch(selected, (node) => {
  if (addition.value && node?.kind === "directory")
    uploadPath.value = contentPath(node.path);
});
watch(step, () => {
  fileName.value = "";
});
onBeforeUnmount(() => {
  request++;
  controller?.abort();
});
function navigate(to: number) {
  if (!busy.value && to < step.value) step.value = to;
}
function editPath(event: Event) {
  if (!addition.value) return;
  selected.value = undefined;
  uploadPath.value = (event.target as HTMLInputElement).value;
}
</script>
<template>
  <div
    class="d-flex flex-wrap justify-content-between align-items-start gap-3 mb-4"
  >
    <div>
      <h1>Update information package</h1>
      <p class="text-break mb-0">{{ name }}</p>
    </div>
    <dl class="d-flex gap-4 border rounded p-3 mb-0">
      <div>
        <dt class="small text-body-secondary">Current</dt>
        <dd class="fw-semibold mb-0">Version {{ currentVersion }}</dd>
      </div>
      <div>
        <dt class="small text-body-secondary">After update</dt>
        <dd class="fw-semibold mb-0">Version {{ nextVersion }}</dd>
      </div>
    </dl>
  </div>
  <section class="border rounded p-3 p-md-4">
    <details class="mb-4">
      <summary class="text-primary">Help</summary>
      <div class="border rounded p-3 mt-2">
        <h2 class="h5">How an information package update works</h2>
        <p>Make one focused change without altering the current version.</p>
        <ol class="mb-0">
          <li>
            <strong>Choose the update.</strong> Add or replace a preservation
            object or metadata file.
          </li>
          <li>
            <strong>Find its location.</strong> Select a directory or file in
            the tree. For additions, you can enter a new directory path.
          </li>
          <li>
            <strong>Upload and apply.</strong> Upload one local file to create a
            new information package version.
          </li>
        </ol>
      </div>
    </details>
    <nav aria-label="Update steps" class="mb-4">
      <ol class="row g-2 list-unstyled mb-0">
        <li
          v-for="(label, index) in steps"
          :key="label"
          class="col-12 col-md-4"
        >
          <button
            type="button"
            class="btn w-100 h-100 text-start"
            :class="
              step === index + 1 ? 'btn-primary' : 'btn-outline-secondary'
            "
            :aria-current="step === index + 1 ? 'step' : undefined"
            :disabled="busy || index + 1 > step"
            @click="navigate(index + 1)"
          >
            <span class="d-block small">Step {{ index + 1 }}</span
            >{{ label }}
          </button>
        </li>
      </ol>
    </nav>
    <div v-if="step === 1">
      <h2 class="h4">Define the update type</h2>
      <p class="text-body-secondary">
        Choose one change to make in this update
      </p>
      <fieldset>
        <legend class="fs-6 fw-semibold">I want to:</legend>
        <label
          v-for="item in choices"
          :key="item.kind"
          class="d-flex align-items-center gap-3 border rounded p-3 mb-2 update-choice"
          :class="{ 'border-primary bg-primary-subtle': kind === item.kind }"
        >
          <input
            v-model="kind"
            type="radio"
            :name="`${id}-kind`"
            :value="item.kind"
            class="form-check-input flex-shrink-0 mt-0"
          />
          <span
            ><span class="d-block fw-semibold">{{ item.title }}</span
            ><span class="small text-body-secondary">{{
              item.description
            }}</span></span
          >
        </label>
      </fieldset>
    </div>
    <div v-else-if="step === 2">
      <h2 class="h4">Locate the change</h2>
      <p class="text-body-secondary">{{ choice.label }}</p>
      <h3 class="h5">{{ locationQuestion }}</h3>
      <p v-if="addition">
        Choose a directory or enter a new directory path under content. Missing
        directories will be created when you upload the file in version
        {{ nextVersion }}.
      </p>
      <p v-else>
        Choose a file from the current version. Download it from the file
        browser, then upload your edited copy using the same filename.
      </p>
      <label :for="`${id}-path`" class="form-label">{{
        addition
          ? "Selected upload path"
          : kind === "edit-metadata"
            ? "Selected metadata file"
            : "Selected preservation object"
      }}</label>
      <input
        :id="`${id}-path`"
        class="form-control font-monospace mb-2"
        :readonly="!addition"
        :value="displayPath"
        :aria-invalid="!!pathError"
        :aria-describedby="`${id}-path-help${pathError ? ` ${id}-path-error` : ''}`"
        :placeholder="
          addition ? 'content/new-directory' : 'Select a file below'
        "
        @input="editPath"
      />
      <p
        v-if="pathError"
        :id="`${id}-path-error`"
        class="text-danger small"
        role="alert"
      >
        {{ pathError }}
      </p>
      <p :id="`${id}-path-help`" class="small text-body-secondary">
        <template v-if="addition"
          >Use / between directory names, for example
          <code>content/metadata/descriptive</code>.</template
        >
        <template v-else
          >File selected in current version {{ currentVersion }}</template
        >
      </p>
      <h3 class="h6 mt-4">Information package contents</h3>
      <p v-if="loading" role="status">Loading files...</p>
      <div v-else-if="error" class="alert alert-danger" role="alert">
        {{ error }}
        <button class="btn btn-sm btn-outline-danger" @click="loadFiles">
          Retry files
        </button>
      </div>
      <FileTree
        v-else-if="listing"
        v-model="selected"
        root="content"
        :files="listing.files"
        :selection-kind="addition ? 'directory' : 'file'"
      >
        <template #actions>
          <a
            v-if="!addition && selected?.kind === 'file'"
            :href="downloadURL"
            class="btn btn-outline-primary ms-sm-auto"
            download
            >Download current file</a
          >
        </template>
      </FileTree>
    </div>
    <div v-else>
      <h2 class="h4">Make your updates</h2>
      <p class="text-body-secondary">{{ choice.label }}</p>
      <p v-if="addition" class="text-break">
        Selected directory: <code>{{ displayPath }}</code
        >. Choose the file you want to include in this update.
      </p>
      <p v-else class="small text-body-secondary text-break">
        Selected file: <code>{{ displayPath }}</code
        >. Edit locally, then upload below.
      </p>
      <UpdateUpload
        v-if="validSelection"
        ref="uploader"
        :uuid="uuid"
        :version="version"
        :kind="kind"
        :path="logicalPath"
        @accepted="emit('accepted', $event)"
        @busy="busy = $event"
        @selected="fileName = $event"
      />
      <p class="small text-body-secondary text-break mt-2">
        Only one file can be uploaded<span v-if="!addition"
          >. The uploaded file must be named <code>{{ selected?.name }}</code
          >.</span
        >
      </p>
      <div class="border rounded bg-body-tertiary p-3 mt-4">
        <h3 class="h5">Applying this update will:</h3>
        <p>{{ choice.action }}</p>
        <dl>
          <dt class="small">
            {{ addition ? "Destination" : "File to replace" }}
          </dt>
          <dd class="font-monospace text-break">{{ destination }}</dd>
        </dl>
        <p class="small mb-0">
          A new information package version {{ nextVersion }} will be created.
          Version {{ currentVersion }} stays unchanged.
        </p>
      </div>
    </div>
    <div class="d-flex flex-wrap gap-2 border-top pt-3 mt-4">
      <button
        v-if="step > 1"
        type="button"
        class="btn btn-outline-secondary"
        :disabled="busy"
        @click="step--"
      >
        Back
      </button>
      <button
        type="button"
        class="btn btn-outline-secondary ms-auto"
        :disabled="busy"
        @click="emit('cancel')"
      >
        Cancel
      </button>
      <button
        v-if="step < 3"
        type="button"
        class="btn btn-primary"
        :disabled="step === 2 && (!validSelection || loading || !!error)"
        @click="step++"
      >
        Next
      </button>
      <button
        v-else
        type="button"
        class="btn btn-primary"
        :disabled="busy || !fileName"
        @click="uploader?.apply()"
      >
        {{ busy ? "Uploading..." : "Apply update" }}
      </button>
    </div>
  </section>
</template>
<style scoped>
.update-choice {
  cursor: pointer;
}
</style>
