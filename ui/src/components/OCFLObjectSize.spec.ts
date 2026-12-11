// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
import { fireEvent, render, screen, waitFor } from "@testing-library/vue";
import { beforeEach, expect, it, vi } from "vitest";

import { client } from "@/client";
import OCFLObjectSize from "@/components/OCFLObjectSize.vue";
import type { FilesResponseBody } from "@/openapi-generator";

vi.mock("@/client", () => ({
  client: { informationPackagesFiles: vi.fn() },
}));

beforeEach(() => {
  vi.mocked(client.informationPackagesFiles)
    .mockReset()
    .mockResolvedValue({ root: "object", files: [], size: 2048 });
});

it("shows the full object's human-readable size with its exact byte count", async () => {
  render(OCFLObjectSize, {
    props: { uuid: "one", status: "completed", version: "v2" },
  });
  expect(await screen.findByText("2 KB")).toBeTruthy();
  expect(screen.getByTitle("2,048 bytes")).toBeTruthy();
  expect(client.informationPackagesFiles).toHaveBeenCalledWith(
    { uuid: "one" },
    expect.anything(),
  );
});

it("waits for completion and refreshes the total when the current version changes", async () => {
  const { rerender } = render(OCFLObjectSize, {
    props: { uuid: "one", status: "processing", version: "v1" },
  });
  expect(client.informationPackagesFiles).not.toHaveBeenCalled();
  await rerender({ status: "completed" });
  await screen.findByText("2 KB");
  vi.mocked(client.informationPackagesFiles).mockResolvedValueOnce({
    root: "object",
    files: [],
    size: 4096,
  });
  await rerender({ version: "v2" });
  await screen.findByText("4 KB");
  await rerender({ status: "processing" });
  expect(screen.queryByText("4 KB")).toBeNull();
  expect(client.informationPackagesFiles).toHaveBeenCalledTimes(2);
});

it("ignores a previous object's late response and displays a real zero total", async () => {
  let resolve!: (value: FilesResponseBody) => void;
  vi.mocked(client.informationPackagesFiles).mockImplementationOnce(
    () => new Promise((done) => (resolve = done)),
  );
  const { rerender } = render(OCFLObjectSize, {
    props: { uuid: "one", status: "completed", version: "v1" },
  });
  await waitFor(() =>
    expect(client.informationPackagesFiles).toHaveBeenCalled(),
  );
  vi.mocked(client.informationPackagesFiles).mockResolvedValueOnce({
    root: "object",
    files: [],
    size: 0,
  });
  await rerender({ uuid: "two" });
  await screen.findByText("0 B");
  resolve({ root: "object", files: [], size: 2048 });
  await Promise.resolve();
  expect(screen.queryByText("2 KB")).toBeNull();
  expect(screen.getByText("0 B")).toBeTruthy();
});

it("offers a retry instead of displaying a failed lookup as zero", async () => {
  vi.mocked(client.informationPackagesFiles).mockRejectedValueOnce(
    new Error("offline"),
  );
  render(OCFLObjectSize, {
    props: { uuid: "one", status: "completed", version: "v1" },
  });
  await screen.findByText("Could not load size.");
  expect(screen.queryByText("0 B")).toBeNull();
  await fireEvent.click(screen.getByRole("button", { name: "Retry size" }));
  await screen.findByText("2 KB");
});
