<script setup lang="ts">
import type { ProvenantInformationPackageStatusEnum } from "@/openapi-generator";

defineProps<{ status: ProvenantInformationPackageStatusEnum }>();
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
