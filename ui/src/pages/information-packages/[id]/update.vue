<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
<script setup lang="ts">
import { onBeforeUnmount, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import UpdateWizard from "@/components/UpdateWizard.vue";
import { useInformationPackagesStore } from "@/stores/informationPackages";
import { useLayoutStore } from "@/stores/layout";

const route = useRoute();
const router = useRouter();
const store = useInformationPackagesStore();
const layout = useLayoutStore();
watch(
  () => route.params,
  (params) => {
    void store.show(String("id" in params ? params.id : ""));
  },
  { immediate: true },
);
watch(
  () => store.detail,
  (item) => {
    layout.updateBreadcrumb([
      {
        route: router.resolve("/information-packages"),
        text: "Information packages",
      },
      {
        route: item
          ? router.resolve(`/information-packages/${item.uuid}`)
          : undefined,
        text: item?.name ?? "Details",
      },
      { text: "Update" },
    ]);
  },
  { immediate: true },
);
function showObject(uuid?: string) {
  void router.push(`/information-packages/${uuid ?? store.detailID}`);
}
onBeforeUnmount(() => {
  store.detailID = "";
  store.detail = null;
});
</script>
<template>
  <RouterLink
    :to="`/information-packages/${store.detailID}`"
    class="d-inline-block mb-3"
    >Back to information package</RouterLink
  >
  <p v-if="store.detailLoading" role="status">Loading information package...</p>
  <div v-if="store.detailError" class="alert alert-danger" role="alert">
    {{ store.detailError }}
    <button class="btn btn-sm btn-outline-danger" @click="store.show()">
      Retry
    </button>
  </div>
  <UpdateWizard
    v-if="store.detail?.status === 'completed' && store.detail.version"
    :uuid="store.detail.uuid"
    :name="store.detail.name"
    :version="store.detail.version"
    @cancel="showObject()"
    @accepted="showObject"
  />
  <div v-else-if="store.detail" class="alert alert-info" role="status">
    Updates are available after successful completion. Return to the information
    package to check its status.
  </div>
</template>
