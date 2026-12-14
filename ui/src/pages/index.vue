<script setup lang="ts">
import Logo from "@/components/Logo.vue";
import { useLayoutStore } from "@/stores/layout";

useLayoutStore().updateBreadcrumb([]);
</script>
<template>
  <div class="home">
    <div class="text-primary mb-4"><Logo class="hero-logo" /></div>
    <p class="text-uppercase small fw-semibold text-body-secondary mb-2">
      Provenant
    </p>
    <h1 class="display-5 mb-4">Provenant workflows, on the web.</h1>
    <p class="lead mb-4">A prototype for product pilot workflows.</p>
    <p class="mb-4">
      Upload a package, follow its progress, and download the complete OCFL
      object or a version's files.
    </p>
    <div class="d-flex gap-3 mb-5">
      <RouterLink to="/upload" class="btn btn-primary px-4"
        >Upload a package</RouterLink
      ><RouterLink to="/packages" class="btn btn-outline-primary"
        >View packages</RouterLink
      >
    </div>
  </div>
</template>
<style scoped>
.home {
  padding-top: 1rem;
}
.hero-logo {
  width: 72px;
  height: 72px;
}
.display-5 {
  font-weight: 600;
  letter-spacing: -0.035em;
  line-height: 1.15;
}
</style>
