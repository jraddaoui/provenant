// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
import { fireEvent, render, screen } from "@testing-library/vue";
import { beforeEach, expect, it, vi } from "vitest";

import { client } from "@/client";
import UpdateWizard from "@/components/UpdateWizard.vue";

vi.mock("@/client", () => ({
  client: { informationPackagesFiles: vi.fn() },
  getPath: () => "/api",
  errorMessage: async () => "Could not load files",
}));

beforeEach(() => {
  vi.mocked(client.informationPackagesFiles)
    .mockReset()
    .mockResolvedValue({ root: "files", size: 3, files: ["folder/data.txt"] });
});

it.each([
  ["Add a new preservation object", true],
  ["Add a new metadata file", true],
  ["Edit a metadata file", false],
  ["Modify a preservation object", false],
] as const)(
  "uses the three steps and correct selection kind for %s",
  async (label, addition) => {
    render(UpdateWizard, {
      props: { uuid: "one", name: "source.zip", version: "v2" },
      global: {
        stubs: {
          UpdateUpload: {
            props: ["path", "kind"],
            template: '<div data-testid="upload">{{ kind }}:{{ path }}</div>',
          },
        },
      },
    });
    await fireEvent.click(
      screen.getByRole("radio", { name: new RegExp(label) }),
    );
    await fireEvent.click(screen.getByRole("button", { name: "Next" }));
    await screen.findByRole("tree");
    expect(client.informationPackagesFiles).toHaveBeenCalledWith(
      { uuid: "one", version: "v2" },
      expect.anything(),
    );
    await fireEvent.click(screen.getByRole("button", { name: "Expand all" }));
    await fireEvent.click(
      screen.getByRole("treeitem", { name: addition ? "data.txt" : "folder" }),
    );
    expect(
      (screen.getByRole("button", { name: "Next" }) as HTMLButtonElement)
        .disabled,
    ).toBe(true);
    expect(
      screen.queryByRole("link", { name: "Download current file" }),
    ).toBeNull();
    await fireEvent.click(screen.getByRole("button", { name: "Expand all" }));
    await fireEvent.click(
      screen.getByRole("treeitem", { name: addition ? "folder" : "data.txt" }),
    );
    if (!addition)
      expect(
        screen
          .getByRole("link", { name: /Download current file/ })
          .getAttribute("href"),
      ).toBe(
        "/api/information-packages/one/download?version=v2&path=folder%2Fdata.txt",
      );
    else
      expect(
        screen.queryByRole("link", { name: "Download current file" }),
      ).toBeNull();
    await fireEvent.click(screen.getByRole("button", { name: "Next" }));
    expect(
      screen.getByRole("heading", { name: "Make your updates" }),
    ).toBeTruthy();
    expect(screen.getByTestId("upload").textContent).toContain(
      addition ? ":folder" : ":folder/data.txt",
    );
    expect(
      screen.queryByRole("link", { name: "Download current file" }),
    ).toBeNull();
    expect(screen.queryByText(/preservation event/i)).toBeNull();
    expect(screen.queryByText(/temporary update/i)).toBeNull();
  },
);
