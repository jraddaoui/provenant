<script setup lang="ts">
import PackageUploadLocal from "@/components/PackageUploadLocal.vue";
import { useLayoutStore } from "@/stores/layout";

useLayoutStore().updateBreadcrumb([{ text: "Upload" }]);
</script>
<template>
  <div>
    <h1 class="mb-4">Upload a package</h1>
    <PackageUploadLocal />
  </div>
</template>
