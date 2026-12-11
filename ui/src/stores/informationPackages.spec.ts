import { createPinia, setActivePinia } from "pinia";
import { beforeEach, expect, it, vi } from "vitest";

import { client } from "@/client";
import type { ListResponseBody } from "@/openapi-generator";
import { useInformationPackagesStore } from "@/stores/informationPackages";

vi.mock("@/client", () => ({
  client: {
    informationPackagesList: vi.fn(),
    informationPackagesShow: vi.fn(),
  },
  errorMessage: async () => "Request failed",
}));
beforeEach(() => {
  setActivePinia(createPinia());
  vi.clearAllMocks();
});

it("discards an old page response when a creation resets pagination", async () => {
  let resolveOld!: (v: ListResponseBody) => void;
  vi.mocked(client.informationPackagesList).mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        resolveOld = resolve;
      }),
  );
  vi.mocked(client.informationPackagesList).mockResolvedValueOnce({
    items: [],
    page: { offset: 0, limit: 20, total: 21 },
  });
  const store = useInformationPackagesStore();
  store.listVisible = true;
  const old = store.load(20);
  await store.handleEvent({
    type: "information_package_created_event",
    uuid: "new",
  });
  resolveOld({ items: [], page: { offset: 20, limit: 20, total: 20 } });
  await old;
  expect(store.page.offset).toBe(0);
  expect(store.page.total).toBe(21);
});

it("polls active detail state to recover a missed terminal event", async () => {
  const store = useInformationPackagesStore();
  store.detailID = "one";
  const item = {
    uuid: "one",
    name: "test.tar",
    status: "processing" as const,
    sourceSize: 4,
    createdAt: new Date(),
    updatedAt: new Date(),
  };
  store.detail = item;
  vi.mocked(client.informationPackagesShow).mockResolvedValue({
    ...item,
    status: "completed",
    version: "v1",
  });
  await store.refreshActive();
  expect(store.detail?.status).toBe("completed");
  await store.refreshActive();
  expect(client.informationPackagesShow).toHaveBeenCalledTimes(1);
});
