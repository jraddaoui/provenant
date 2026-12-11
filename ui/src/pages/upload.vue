<script setup lang="ts">
import InformationPackageUploadLocal from "@/components/InformationPackageUploadLocal.vue";
import { useLayoutStore } from "@/stores/layout";

useLayoutStore().updateBreadcrumb([{ text: "Upload" }]);
</script>
<template>
  <div>
    <h1 class="mb-4">Upload an information package</h1>
    <InformationPackageUploadLocal />
  </div>
</template>
