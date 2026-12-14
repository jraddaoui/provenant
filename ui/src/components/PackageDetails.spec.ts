// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
import { createTestingPinia } from "@pinia/testing";
import { render, screen } from "@testing-library/vue";
import { expect, it, vi } from "vitest";
import { nextTick } from "vue";

import Details from "@/pages/packages/[id]/index.vue";
import { usePackagesStore } from "@/stores/packages";

vi.mock("vue-router", () => ({
  useRoute: () => ({ params: { id: "one" } }),
  useRouter: () => ({ resolve: () => ({ href: "/packages" }) }),
}));

it("shows the persisted no-change warning and clears it for the next update", async () => {
  const pinia = createTestingPinia({
    createSpy: vi.fn,
    initialState: {
      packages: {
        detail: {
          uuid: "one",
          name: "source.zip",
          status: "completed",
          sourceSize: 1,
          createdAt: new Date(2026, 0, 9, 0, 30),
          updatedAt: new Date(2026, 1, 7, 23, 30),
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
  expect(screen.getByText("Current version: v2")).toBeTruthy();
  expect(screen.getByText("2026-01-09 00:30:00").getAttribute("datetime")).toBe(
    new Date(2026, 0, 9, 0, 30).toISOString(),
  );
  expect(screen.getByText("2026-02-07 23:30:00").getAttribute("datetime")).toBe(
    new Date(2026, 1, 7, 23, 30).toISOString(),
  );
  const store = usePackagesStore();
  store.detail!.status = "processing";
  await nextTick();
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.getByRole("status").textContent).toContain("being processed");
});
