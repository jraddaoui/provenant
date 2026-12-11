<script setup lang="ts">
import IconMenu from "~icons/clarity/menu-line";

import Breadcrumb from "@/components/Breadcrumb.vue";
import Logo from "@/components/Logo.vue";
import ThemeToggle from "@/components/ThemeToggle.vue";
import { useLayoutStore } from "@/stores/layout";

const layout = useLayoutStore();
</script>
<template>
  <header class="bg-body border-bottom sticky-top">
    <nav class="navbar navbar-expand-md p-0 flex-nowrap">
      <button
        type="button"
        class="navbar-toggler btn border-0 p-3"
        data-bs-toggle="offcanvas"
        data-bs-target="#menu-offcanvas"
        aria-controls="menu-offcanvas"
        aria-label="Open navigation"
      >
        <IconMenu />
      </button>
      <button
        type="button"
        class="btn p-3 d-none d-md-block"
        :aria-label="
          (layout.sidebarCollapsed ? 'Expand' : 'Collapse') + ' navigation'
        "
        @click="layout.toggleSidebar()"
      >
        <IconMenu class="fs-4" />
      </button>
      <RouterLink
        to="/"
        class="navbar-brand text-decoration-none m-0 d-flex align-items-center gap-2 fw-semibold text-primary flex-shrink-0"
        ><Logo aria-hidden="true" /><span>Provenant</span></RouterLink
      >
      <div class="ms-3 flex-grow-1 min-w-0 d-none d-lg-block overflow-hidden">
        <Breadcrumb />
      </div>
      <ThemeToggle compact class="ms-auto me-2 flex-shrink-0" />
    </nav>
  </header>
</template>
<style scoped lang="scss">
header {
  min-height: $header-height;
}
.navbar {
  // Include the header border in the height reserved above the sidebar.
  min-height: calc($header-height - var(--bs-border-width));
}
@media (max-width: 400px) {
  .navbar-brand {
    font-size: 1rem;
  }
}
</style>
