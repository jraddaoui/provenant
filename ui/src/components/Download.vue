<script setup lang="ts">
import Dropdown from "bootstrap/js/dist/dropdown";
import { onBeforeUnmount, onMounted, ref, watch } from "vue";

import { client, errorMessage, getPath } from "@/client";
import type { OCFLVersion } from "@/openapi-generator";

const props = defineProps<{ uuid: string; status: string }>();
const versions = ref<OCFLVersion[]>([]);
const loading = ref(false);
const error = ref("");
const button = ref<HTMLElement | null>(null);
let dropdown: Dropdown | undefined;
let request = 0;
onMounted(() => {
  if (button.value) dropdown = new Dropdown(button.value);
});
onBeforeUnmount(() => {
  request++;
  dropdown?.dispose();
});
async function load() {
  const current = ++request;
  versions.value = [];
  error.value = "";
  if (props.status !== "completed") {
    loading.value = false;
    return;
  }
  loading.value = true;
  try {
    const result = await client.informationPackagesVersions({
      uuid: props.uuid,
    });
    if (current === request) versions.value = result;
  } catch (cause) {
    const message = await errorMessage(cause);
    if (current === request) error.value = message;
  } finally {
    if (current === request) loading.value = false;
  }
}
watch(() => [props.uuid, props.status], load, { immediate: true });
const href = (version?: string) =>
  `${getPath()}/information-packages/${encodeURIComponent(props.uuid)}/download${version ? `?version=${encodeURIComponent(version)}` : ""}`;
</script>
<template>
  <div class="dropdown">
    <button
      ref="button"
      class="btn btn-primary dropdown-toggle"
      type="button"
      data-bs-toggle="dropdown"
      aria-expanded="false"
      :disabled="
        status !== 'completed' || loading || !!error || !versions.length
      "
    >
      Download
    </button>
    <ul class="dropdown-menu">
      <li>
        <a class="dropdown-item text-decoration-none" :href="href()" download
          ><span>Full information package (OCFL)</span
          ><small class="d-block text-body-secondary"
            >All versions and history</small
          ></a
        >
      </li>
      <li><hr class="dropdown-divider" /></li>
      <li v-for="version in versions" :key="version.id">
        <a
          class="dropdown-item text-decoration-none"
          :href="href(version.id)"
          download
          >Version {{ version.id.slice(1) }} content</a
        >
      </li>
    </ul>
  </div>
  <p v-if="status !== 'completed'" class="small text-body-secondary mt-2">
    Available after successful completion.
  </p>
  <p v-else-if="loading" class="small mt-2" role="status">
    Loading versions...
  </p>
  <div v-else-if="error" class="alert alert-danger mt-2" role="alert">
    {{ error }}
    <button class="btn btn-sm btn-outline-danger" @click="load">
      Retry versions
    </button>
  </div>
</template>
