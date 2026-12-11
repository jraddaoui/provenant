import { fireEvent, render, screen, waitFor } from "@testing-library/vue";
import { expect, it, vi } from "vitest";

import { client } from "@/client";
import Download from "@/components/Download.vue";

vi.mock("@/client", () => ({
  client: { informationPackagesVersions: vi.fn() },
  getPath: () => "/api",
  errorMessage: async () => "Could not load versions",
}));

it("keeps unfinished objects disabled without inventing versions", () => {
  render(Download, { props: { uuid: "one", status: "processing" } });
  expect(
    screen.getByRole("button", { name: "Download" }).hasAttribute("disabled"),
  ).toBe(true);
  expect(screen.queryByText("Version 1 content")).toBeNull();
});

it("links full history and every inventory version as native downloads", async () => {
  vi.mocked(client.informationPackagesVersions).mockResolvedValue([
    { id: "v2", created: new Date() },
    { id: "v1", created: new Date() },
  ]);
  render(Download, { props: { uuid: "one", status: "completed" } });
  await waitFor(() =>
    expect(
      screen.getByRole("button", { name: "Download" }).hasAttribute("disabled"),
    ).toBe(false),
  );
  await fireEvent.click(screen.getByRole("button", { name: "Download" }));
  expect(
    screen
      .getByText("Full information package (OCFL)")
      .closest("a")
      ?.getAttribute("href"),
  ).toBe("/api/information-packages/one/download");
  expect(screen.getByText("Version 2 content").getAttribute("href")).toBe(
    "/api/information-packages/one/download?version=v2",
  );
  expect(screen.getByText("Version 1 content")).toBeTruthy();
});
