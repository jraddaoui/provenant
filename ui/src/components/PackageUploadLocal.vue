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
  void router.push(`/packages/${uuid}`);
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
      What can I upload, and what happens during ingest?
    </summary>
    <div class="mt-3">
      <p>
        Package must be compressed for upload. Supported formats: ZIP, 7z, RAR,
        or TAR (with gzip, bzip2, XZ, Zstandard, Brotli, LZ4, lzip, MinLZ,
        Snappy/S2 or zlib compression).
      </p>
      <p>
        All package files are retained, including hidden files. However, empty
        directories and/or filesystem attributes will be discarded, as these are
        not part of the OCFL file state. Additionally, one outer wrapping
        directory will be removed during ingest.
      </p>
      <p class="mb-0">
        A copy of the original compressed package is retained for recovery.
      </p>
    </div>
  </details>
  <div v-if="error" class="alert alert-danger" role="alert">
    {{ error }}
    <RouterLink to="/packages">Check the packages list</RouterLink>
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
