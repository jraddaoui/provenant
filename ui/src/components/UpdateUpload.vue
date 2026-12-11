<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
<script setup lang="ts">
import "@uppy/core/css/style.css";
import "@uppy/dashboard/css/style.css";
import Dashboard from "@uppy/vue/dashboard";
import { computed, onBeforeUnmount, ref, watch } from "vue";

import { useTheme } from "@/composables/useTheme";
import { type UpdateInputs, createUpdateUploader } from "@/upload";

const props = defineProps<UpdateInputs>();
const emit = defineEmits<{
  accepted: [uuid: string];
  busy: [value: boolean];
  selected: [name: string];
}>();
const error = ref("");
const checkStatus = ref(false);
const { theme } = useTheme();
const { uppy } = createUpdateUploader(props, (uuid) => emit("accepted", uuid));
const selected = () => emit("selected", uppy.getFiles()[0]?.name ?? "");
uppy.on("file-added", selected);
uppy.on("file-removed", selected);
uppy.on("upload", () => {
  error.value = "";
  checkStatus.value = false;
  emit("busy", true);
});
uppy.on("upload-error", (_file, cause, response) => {
  error.value = cause.message;
  // Validation and version conflicts reject this update before acceptance.
  checkStatus.value = response?.status !== 400 && response?.status !== 409;
});
uppy.on("complete", () => emit("busy", false));
const options = computed(() => ({
  theme: theme.value,
  width: "100%",
  height: 300,
  proudlyDisplayPoweredByUppy: false,
  hideUploadButton: true,
  locale: {
    strings: {
      dropPasteFiles: "Drop your file here or %{browseFiles}",
      browseFiles: "browse file",
    },
  },
}));
watch(theme, (value) =>
  uppy.getPlugin("Dashboard")?.setOptions({ theme: value }),
);
onBeforeUnmount(() => uppy.destroy());
async function apply() {
  try {
    await uppy.upload();
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : "Upload failed.";
    checkStatus.value = true;
    emit("busy", false);
  }
}
defineExpose({ apply });
</script>
<template>
  <div v-if="error" class="alert alert-danger" role="alert">
    {{ error }}
    <template v-if="checkStatus">
      <a :href="`/information-packages/${encodeURIComponent(uuid)}`"
        >Check the information package status</a
      >
      before retrying.
    </template>
  </div>
  <Dashboard :uppy="uppy" :props="options" />
</template>
<style scoped>
:deep(.uppy-Root),
:deep(.uppy-u-reset) {
  font-family: var(--bs-body-font-family);
}
:deep(.uppy-Dashboard-inner) {
  border-radius: var(--bs-border-radius);
  border-color: var(--bs-border-color);
  background: var(--bs-tertiary-bg);
}
</style>
