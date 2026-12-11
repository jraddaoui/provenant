<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
import { prettierBytes } from "@transloadit/prettier-bytes";
import { onBeforeUnmount, ref, watch } from "vue";

import { client } from "@/client";

const props = defineProps<{
  uuid: string;
  status: string;
  version?: string;
}>();
const size = ref<number | null>(null);
const loading = ref(false);
const error = ref(false);
let request = 0;
let controller: AbortController | undefined;

async function load() {
  const current = ++request;
  controller?.abort();
  size.value = null;
  error.value = false;
  loading.value = false;
  if (props.status !== "completed") return;
  controller = new AbortController();
  loading.value = true;
  try {
    const listing = await client.informationPackagesFiles(
      { uuid: props.uuid },
      { signal: controller.signal },
    );
    if (current === request) size.value = listing.size;
  } catch {
    if (current === request) error.value = true;
  } finally {
    if (current === request) loading.value = false;
  }
}

watch(() => [props.uuid, props.status, props.version], load, {
  immediate: true,
});
onBeforeUnmount(() => {
  request++;
  controller?.abort();
});
</script>

<template>
  <span v-if="loading" role="status">Loading...</span>
  <span v-else-if="error" role="alert">
    Could not load size.
    <button class="btn btn-sm btn-outline-danger ms-2" @click="load">
      Retry size
    </button>
  </span>
  <span v-else-if="size !== null" :title="`${size.toLocaleString()} bytes`">{{
    prettierBytes(size)
  }}</span>
  <span v-else>-</span>
</template>
