<script setup lang="ts">
import type { ProvenantPackageStatusEnum } from "@/openapi-generator";

defineProps<{ status: ProvenantPackageStatusEnum }>();
const classes = {
  queued: "secondary",
  processing: "info",
  completed: "success",
  error: "danger",
  canceled: "warning",
};
</script>
<template>
  <span
    class="badge text-capitalize"
    :class="`bg-${classes[status]}-subtle text-${classes[status]}-emphasis`"
    >{{ status }}</span
  >
</template>
