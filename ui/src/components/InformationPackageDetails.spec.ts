// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
import { createTestingPinia } from "@pinia/testing";
import { render, screen } from "@testing-library/vue";
import { expect, it, vi } from "vitest";
import { nextTick } from "vue";

import Details from "@/pages/information-packages/[id]/index.vue";
import { useInformationPackagesStore } from "@/stores/informationPackages";

vi.mock("vue-router", () => ({
  useRoute: () => ({ params: { id: "one" } }),
  useRouter: () => ({ resolve: () => ({ href: "/information-packages" }) }),
}));

it("shows the persisted no-change warning and clears it for the next update", async () => {
  const pinia = createTestingPinia({
    createSpy: vi.fn,
    initialState: {
      "information-packages": {
        detail: {
          uuid: "one",
          name: "source.zip",
          status: "completed",
          sourceSize: 1,
          createdAt: new Date("2026-12-14T12:00:00Z"),
          updatedAt: new Date("2026-12-14T12:00:00Z"),
          version: "v2",
          updateKind: "edit-metadata",
          updateUnchanged: true,
        },
      },
    },
  });
  render(Details, {
    global: {
      plugins: [pinia],
      stubs: {
        RouterLink: true,
        Download: true,
        FileBrowser: true,
        OCFLObjectSize: true,
        UUID: true,
      },
    },
  });
  expect(screen.getByRole("alert").textContent?.trim()).toBe(
    "No changes detected, a new version was not created",
  );
  expect(screen.getByRole("alert").classList.contains("alert-warning")).toBe(
    true,
  );
  expect(screen.queryByText(/update completed/)).toBeNull();
  expect(screen.getByText("v2")).toBeTruthy();
  const store = useInformationPackagesStore();
  store.detail!.status = "processing";
  await nextTick();
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.getByRole("status").textContent).toContain("being processed");
});
