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
    <p class="lead mb-4">
      A prototype for Provenant workflows. Its first capability creates OCFL
      objects from archived information packages.
    </p>
    <p class="mb-4">
      Upload an archive, follow its progress, and download the complete OCFL
      object or a version's files.
    </p>
    <div class="d-flex gap-3 mb-5">
      <RouterLink to="/upload" class="btn btn-primary px-4"
        >Upload an information package</RouterLink
      ><RouterLink to="/information-packages" class="btn btn-outline-primary"
        >View information packages</RouterLink
      >
    </div>
    <div class="border-top pt-4 text-body-secondary">
      <h2 class="h5 text-body">A proof of concept</h2>
      <p>
        Regular file bytes and logical paths are recorded in an OCFL 1.1 object.
        The source archive is retained separately.
      </p>
      <p>
        Integrity checks do not authenticate provenance or historical truth.
        This prototype does not establish production readiness.
      </p>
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
