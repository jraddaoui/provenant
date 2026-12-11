<script setup lang="ts">
import "@uppy/core/css/style.css";
import "@uppy/dashboard/css/style.css";
import Dashboard from "@uppy/vue/dashboard";
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useRouter } from "vue-router";

import { useTheme } from "@/composables/useTheme";
import { createUploader } from "@/upload";

const error = ref("");
const router = useRouter();
const { theme } = useTheme();
const { uppy } = createUploader((uuid) => {
  void router.push(`/information-packages/${uuid}`);
});
uppy.on("upload-error", (_file, cause) => {
  error.value = cause.message;
});
uppy.on("upload", () => {
  error.value = "";
});
const dashboardOptions = computed(() => ({
  theme: theme.value,
  width: "100%",
  height: 340,
  proudlyDisplayPoweredByUppy: false,
}));
watch(theme, (value) =>
  uppy.getPlugin("Dashboard")?.setOptions({ theme: value }),
);
onBeforeUnmount(() => uppy.destroy());
</script>
<template>
  <p>Upload one information package as a ZIP, TAR, 7z or RAR archive.</p>
  <details class="mb-4 border rounded p-3">
    <summary class="fw-semibold">
      Supported archives and retained content
    </summary>
    <div class="mt-3">
      <p>
        Compressed archives are supported, including TAR with gzip, bzip2, XZ,
        Zstandard, Brotli, LZ4, lzip, MinLZ, Snappy/S2 or zlib compression.
        Password-protected and multipart archives are not supported. A
        compressed file must contain an archive.
      </p>
      <p class="mb-0">
        All regular files are retained, including hidden files. One outer
        wrapping directory is removed. Empty directories and filesystem
        attributes are not part of the OCFL file state. The original archive is
        retained for recovery.
      </p>
    </div>
  </details>
  <div v-if="error" class="alert alert-danger" role="alert">
    {{ error }}
    <RouterLink to="/information-packages"
      >Check the information packages list</RouterLink
    >
    before retrying if the response was interrupted.
  </div>
  <Dashboard :uppy="uppy" :props="dashboardOptions" />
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
