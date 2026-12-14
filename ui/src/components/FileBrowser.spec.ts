// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
import { fireEvent, render, screen, waitFor } from "@testing-library/vue";
import { beforeEach, expect, it, vi } from "vitest";

import { client } from "@/client";
import FileBrowser from "@/components/FileBrowser.vue";
import type { FilesResponseBody } from "@/openapi-generator";

vi.mock("@/client", () => ({
  client: {
    informationPackagesVersions: vi.fn(),
    informationPackagesFiles: vi.fn(),
  },
  getPath: () => "/api",
  errorMessage: async () => "Could not load files",
}));

beforeEach(() => {
  vi.mocked(client.informationPackagesVersions)
    .mockReset()
    .mockResolvedValue([
      { id: "v2", created: new Date() },
      { id: "v1", created: new Date() },
    ]);
  vi.mocked(client.informationPackagesFiles)
    .mockReset()
    .mockImplementation(async ({ version }) =>
      version
        ? {
            root: "content",
            size: version === "v2" ? 16 : 21,
            files: [
              "same.txt",
              `${version}/nested/file.txt`,
              "__proto__/safe.txt",
            ],
          }
        : {
            root: "object",
            size: 2000,
            files: ["inventory.json", "v1/content/digest", "v2/inventory.json"],
          },
    );
});

it("browses the latest logical version and switches to full history or older versions", async () => {
  render(FileBrowser, { props: { uuid: "one", status: "completed" } });
  await screen.findByRole("tree", { name: "Package files" });
  expect(client.informationPackagesFiles).toHaveBeenLastCalledWith(
    { uuid: "one", version: "v2" },
    expect.anything(),
  );
  expect(screen.getByRole("treeitem", { name: "same.txt" })).toBeTruthy();
  expect(screen.getByText("Selected version size:").textContent).toContain(
    "16 B",
  );
  expect(
    screen
      .getByRole("link", { name: "Download this view" })
      .getAttribute("href"),
  ).toBe("/api/information-packages/one/download?version=v2");
  await fireEvent.update(screen.getByLabelText("Browse"), "");
  await screen.findByRole("treeitem", { name: "inventory.json" });
  expect(screen.getByText("Stored package size:").textContent).toContain(
    "2.0 KB",
  );
  expect(screen.queryByText(/Selected version size:/)).toBeNull();
  expect(
    screen
      .getByRole("link", { name: "Download this view" })
      .getAttribute("href"),
  ).toBe("/api/information-packages/one/download");
  await fireEvent.update(screen.getByLabelText("Browse"), "v1");
  await waitFor(() =>
    expect(client.informationPackagesFiles).toHaveBeenLastCalledWith(
      { uuid: "one", version: "v1" },
      expect.anything(),
    ),
  );
  await screen.findByRole("treeitem", { name: "same.txt" });
  expect(screen.queryByRole("treeitem", { name: "inventory.json" })).toBeNull();
  expect(screen.getByText("Selected version size:").textContent).toContain(
    "21 B",
  );
});

it("expands and collapses all directories and supports keyboard expansion", async () => {
  render(FileBrowser, { props: { uuid: "one", status: "completed" } });
  await screen.findByRole("tree");
  expect(screen.queryByRole("treeitem", { name: "file.txt" })).toBeNull();
  await fireEvent.click(screen.getByRole("button", { name: "Expand all" }));
  expect(screen.getByRole("treeitem", { name: "file.txt" })).toBeTruthy();
  expect(screen.getByRole("treeitem", { name: "safe.txt" })).toBeTruthy();
  await fireEvent.click(screen.getByRole("button", { name: "Collapse all" }));
  expect(screen.getAllByRole("treeitem")).toHaveLength(1);
  const root = screen.getByRole("treeitem", { name: "content" });
  root.focus();
  await fireEvent.keyDown(root, { key: "ArrowRight" });
  await screen.findByRole("treeitem", { name: "same.txt" });
  expect(root.getAttribute("aria-expanded")).toBe("true");
});

it("does not request files until processing completes", async () => {
  const { rerender } = render(FileBrowser, {
    props: { uuid: "one", status: "processing" },
  });
  expect(client.informationPackagesVersions).not.toHaveBeenCalled();
  expect(client.informationPackagesFiles).not.toHaveBeenCalled();
  expect(screen.queryByRole("tree")).toBeNull();
  expect(
    screen.queryByText(/(?:Selected version|Stored package) size:/),
  ).toBeNull();
  await rerender({ uuid: "one", status: "completed" });
  await screen.findByRole("tree");
});

it("clears failed views and allows retry", async () => {
  vi.mocked(client.informationPackagesFiles).mockRejectedValueOnce(
    new Error("unavailable"),
  );
  render(FileBrowser, { props: { uuid: "one", status: "completed" } });
  await screen.findByRole("alert");
  expect(screen.queryByRole("tree")).toBeNull();
  await fireEvent.click(screen.getByRole("button", { name: "Retry files" }));
  await screen.findByRole("tree");
  expect(screen.queryByRole("alert")).toBeNull();
});

it("ignores a stale response after navigation to another package", async () => {
  let resolve!: (value: FilesResponseBody) => void;
  vi.mocked(client.informationPackagesFiles).mockImplementationOnce(
    () =>
      new Promise((done) => {
        resolve = done;
      }),
  );
  const { rerender } = render(FileBrowser, {
    props: { uuid: "one", status: "completed" },
  });
  await waitFor(() =>
    expect(client.informationPackagesFiles).toHaveBeenCalled(),
  );
  await rerender({ uuid: "two", status: "completed" });
  await screen.findByRole("treeitem", { name: "same.txt" });
  resolve({ root: "object", files: ["stale.txt"], size: 999 });
  await waitFor(() => expect(screen.queryByText("stale.txt")).toBeNull());
  expect(screen.getByRole("treeitem", { name: "same.txt" })).toBeTruthy();
  expect(screen.getByText("Selected version size:").textContent).toContain(
    "16 B",
  );
  expect(screen.queryByText(/Stored package size:/)).toBeNull();
});

it("clears the previous size while a new view loads and when it fails", async () => {
  render(FileBrowser, { props: { uuid: "one", status: "completed" } });
  await screen.findByText("16 B");
  let reject!: (reason: Error) => void;
  vi.mocked(client.informationPackagesFiles).mockImplementationOnce(
    () =>
      new Promise((_resolve, fail) => {
        reject = fail;
      }),
  );
  await fireEvent.update(screen.getByLabelText("Browse"), "");
  expect(
    screen.queryByText(/(?:Selected version|Stored package) size:/),
  ).toBeNull();
  reject(new Error("unavailable"));
  await screen.findByRole("alert");
  expect(
    screen.queryByText(/(?:Selected version|Stored package) size:/),
  ).toBeNull();
});

it("shows a zero-byte version size", async () => {
  vi.mocked(client.informationPackagesFiles).mockResolvedValue({
    root: "content",
    files: ["empty.txt"],
    size: 0,
  });
  render(FileBrowser, { props: { uuid: "one", status: "completed" } });
  expect(await screen.findByText("0 B")).toBeTruthy();
});

it("downloads only the selected file using its relative path and current scope", async () => {
  render(FileBrowser, { props: { uuid: "one", status: "completed" } });
  const file = await screen.findByRole("treeitem", { name: "same.txt" });
  expect(
    screen.queryByRole("link", { name: "Download selected file" }),
  ).toBeNull();
  await fireEvent.click(file);
  expect(
    screen
      .getByRole("link", { name: "Download selected file" })
      .getAttribute("href"),
  ).toBe("/api/information-packages/one/download?version=v2&path=same.txt");
  await fireEvent.click(screen.getByRole("treeitem", { name: "v2" }));
  expect(
    screen.queryByRole("link", { name: "Download selected file" }),
  ).toBeNull();
  await fireEvent.click(screen.getByRole("treeitem", { name: "content" }));
  expect(
    screen.queryByRole("link", { name: "Download selected file" }),
  ).toBeNull();
  await fireEvent.update(screen.getByLabelText("Browse"), "");
  const inventory = await screen.findByRole("treeitem", {
    name: "inventory.json",
  });
  expect(
    screen.queryByRole("link", { name: "Download selected file" }),
  ).toBeNull();
  await fireEvent.click(inventory);
  expect(
    screen
      .getByRole("link", { name: "Download selected file" })
      .getAttribute("href"),
  ).toBe("/api/information-packages/one/download?path=inventory.json");
  await fireEvent.click(screen.getByRole("treeitem", { name: "v1" }));
  expect(
    screen.queryByRole("link", { name: "Download selected file" }),
  ).toBeNull();
  await fireEvent.click(screen.getByRole("treeitem", { name: "object" }));
  expect(
    screen.queryByRole("link", { name: "Download selected file" }),
  ).toBeNull();
  expect(screen.getByRole("link", { name: "Download this view" })).toBeTruthy();
});

it("encodes nested filenames without including the synthetic download root", async () => {
  vi.mocked(client.informationPackagesFiles).mockResolvedValue({
    root: "content",
    size: 0,
    files: ["folder/a +%#?\u00e9.txt"],
  });
  render(FileBrowser, { props: { uuid: "one", status: "completed" } });
  await screen.findByRole("tree");
  await fireEvent.click(screen.getByRole("button", { name: "Expand all" }));
  await fireEvent.click(
    screen.getByRole("treeitem", { name: "a +%#?\u00e9.txt" }),
  );
  const link = screen.getByRole("link", { name: "Download selected file" });
  const url = new URL(link.getAttribute("href")!, "http://localhost");
  expect(url.searchParams.get("path")).toBe("folder/a +%#?\u00e9.txt");
  expect(link.hasAttribute("download")).toBe(true);
});
