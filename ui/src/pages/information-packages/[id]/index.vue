<script setup lang="ts">
import { prettierBytes } from "@transloadit/prettier-bytes";
import { onBeforeUnmount, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import Download from "@/components/Download.vue";
import FileBrowser from "@/components/FileBrowser.vue";
import OCFLObjectSize from "@/components/OCFLObjectSize.vue";
import StatusBadge from "@/components/StatusBadge.vue";
import UUID from "@/components/UUID.vue";
import {
  isActive,
  useInformationPackagesStore,
} from "@/stores/informationPackages";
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
      { text: item?.name ?? "Details" },
    ]);
  },
  { immediate: true },
);
onBeforeUnmount(() => {
  store.detailID = "";
  store.detail = null;
});
</script>
<template>
  <RouterLink to="/information-packages" class="d-inline-block mb-3"
    >Back to information packages</RouterLink
  >
  <div
    class="d-flex flex-wrap align-items-start justify-content-between gap-3 mb-4"
  >
    <h1 class="mb-0 text-break">
      {{ store.detail?.name ?? "Information package details" }}
    </h1>
    <RouterLink
      v-if="store.detail?.status === 'completed'"
      :to="`/information-packages/${store.detail.uuid}/update`"
      class="btn btn-primary"
      >Update</RouterLink
    >
  </div>
  <div v-if="store.detailError" class="alert alert-danger" role="alert">
    {{ store.detailError }}
    <button class="btn btn-sm btn-outline-danger" @click="store.show()">
      Retry
    </button>
  </div>
  <p v-if="store.detailLoading" role="status">Loading information package...</p>
  <template v-if="store.detail">
    <div
      v-if="store.detail.status === 'error'"
      class="alert alert-danger"
      role="alert"
    >
      {{
        store.detail.updateKind
          ? "Update failed. Check the failure details below."
          : "Creation failed. No OCFL download is available. Check the source information package before submitting it again."
      }}
    </div>
    <div
      v-else-if="store.detail.status === 'canceled'"
      class="alert alert-warning"
    >
      {{
        store.detail.updateKind
          ? "Update was canceled."
          : "Creation was canceled."
      }}
      No OCFL download is available.
    </div>
    <div
      v-else-if="isActive(store.detail)"
      class="alert alert-info"
      role="status"
    >
      {{
        store.detail.status === "queued"
          ? store.detail.updateKind
            ? "Your information package update is queued for processing."
            : "Your information package is queued for processing."
          : store.detail.updateKind
            ? "Your information package update is being processed."
            : "Your information package is being processed."
      }}
      This page updates automatically.
    </div>
    <div
      v-else-if="store.detail.updateUnchanged"
      class="alert alert-warning"
      role="alert"
    >
      No changes detected, a new version was not created
    </div>
    <div v-else class="alert alert-success" role="status">
      {{
        store.detail.updateKind
          ? "Information package update completed."
          : "Information package creation completed."
      }}
      Your information package is ready to download.
    </div>
    <dl class="row border rounded p-4 mt-4 mx-0">
      <dt class="col-sm-3 mb-2">Name</dt>
      <dd class="col-sm-9">{{ store.detail.name }}</dd>
      <dt class="col-sm-3 mb-2">UUID</dt>
      <dd class="col-sm-9"><UUID :id="store.detail.uuid" /></dd>
      <dt class="col-sm-3 mb-2">Status</dt>
      <dd class="col-sm-9"><StatusBadge :status="store.detail.status" /></dd>
      <dt class="col-sm-3 mb-2">Original size</dt>
      <dd
        class="col-sm-9"
        :title="`${store.detail.sourceSize.toLocaleString()} bytes`"
      >
        {{ prettierBytes(store.detail.sourceSize) }}
      </dd>
      <dt class="col-sm-3 mb-2">Total size</dt>
      <dd class="col-sm-9">
        <OCFLObjectSize
          :uuid="store.detail.uuid"
          :status="store.detail.status"
          :version="store.detail.version"
        />
      </dd>
      <dt class="col-sm-3 mb-2">Created</dt>
      <dd class="col-sm-9">
        <time :datetime="store.detail.createdAt.toISOString()">{{
          store.detail.createdAt.toLocaleString()
        }}</time>
      </dd>
      <dt class="col-sm-3 mb-2">Last updated</dt>
      <dd class="col-sm-9">
        <time :datetime="store.detail.updatedAt.toISOString()">{{
          store.detail.updatedAt.toLocaleString()
        }}</time>
      </dd>
      <dt class="col-sm-3 mb-2">Current version</dt>
      <dd class="col-sm-9">{{ store.detail.version || "-" }}</dd>
      <dt class="col-sm-3 mb-0">Download</dt>
      <dd class="col-sm-9 mb-0">
        <Download :uuid="store.detail.uuid" :status="store.detail.status" />
      </dd>
    </dl>
    <p v-if="store.detail.failure" class="alert alert-danger">
      {{ store.detail.failure }}
    </p>
    <p v-if="store.detail.cleanupWarning" class="alert alert-warning">
      {{ store.detail.cleanupWarning }}
    </p>
    <p class="text-body-secondary small">
      The source archive is retained. A version download contains its logical
      file state; the full information package download retains its OCFL
      history.
    </p>
    <FileBrowser :uuid="store.detail.uuid" :status="store.detail.status" />
  </template>
</template>
