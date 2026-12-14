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
    .mockResolvedValue({
      root: "content",
      size: 3,
      files: ["folder/data.txt"],
    });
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
    expect((screen.getByRole("textbox") as HTMLInputElement).value).toBe(
      addition ? "content/folder" : "content/folder/data.txt",
    );
    await fireEvent.click(screen.getByRole("button", { name: "Next" }));
    expect(
      screen.getByRole("heading", { name: "Make your updates" }),
    ).toBeTruthy();
    expect(screen.getByTestId("upload").textContent).toContain(
      addition ? ":folder" : ":folder/data.txt",
    );
    expect(
      screen.getByText(
        addition ? "content/folder/your-file" : "content/folder/data.txt",
        { selector: "dd" },
      ),
    ).toBeTruthy();
    expect(
      screen.getByText(
        addition ? "content/folder" : "content/folder/data.txt",
        { selector: "code" },
      ),
    ).toBeTruthy();
    expect(
      screen.queryByRole("link", { name: "Download current file" }),
    ).toBeNull();
    expect(screen.queryByText(/preservation event/i)).toBeNull();
    expect(screen.queryByText(/temporary update/i)).toBeNull();
  },
);

it.each(["Add a new preservation object", "Add a new metadata file"])(
  "creates nested directories from an editable content path for %s",
  async (label) => {
    render(UpdateWizard, {
      props: { uuid: "one", name: "source.zip", version: "v2" },
      global: {
        stubs: {
          UpdateUpload: {
            props: ["path"],
            emits: ["selected"],
            template:
              "<button @click=\"$emit('selected', 'new.txt')\">Upload to {{ path }}</button>",
          },
        },
      },
    });
    await fireEvent.click(
      screen.getByRole("radio", { name: new RegExp(label) }),
    );
    await fireEvent.click(screen.getByRole("button", { name: "Next" }));
    await screen.findByRole("tree");
    await fireEvent.click(screen.getByRole("treeitem", { name: "content" }));
    const input = screen.getByLabelText(
      "Selected upload path",
    ) as HTMLInputElement;
    expect(input.value).toBe("content");
    expect(input.readOnly).toBe(false);
    await fireEvent.update(input, "content/new/nested");
    await fireEvent.click(screen.getByRole("button", { name: "Next" }));
    await fireEvent.click(
      screen.getByRole("button", { name: "Upload to new/nested" }),
    );
    expect(
      screen.getByText("content/new/nested", { selector: "code" }),
    ).toBeTruthy();
    expect(screen.getByText("content/new/nested/new.txt")).toBeTruthy();
    await fireEvent.click(screen.getByRole("button", { name: "Back" }));
    expect(
      (screen.getByLabelText("Selected upload path") as HTMLInputElement).value,
    ).toBe("content/new/nested");
    await fireEvent.click(screen.getByRole("treeitem", { name: "folder" }));
    expect(
      (screen.getByLabelText("Selected upload path") as HTMLInputElement).value,
    ).toBe("content/folder");
  },
);

it("blocks unsafe directories and file ancestors before uploading", async () => {
  render(UpdateWizard, {
    props: { uuid: "one", name: "source.zip", version: "v2" },
  });
  await fireEvent.click(screen.getByRole("button", { name: "Next" }));
  await screen.findByRole("tree");
  const input = screen.getByLabelText(
    "Selected upload path",
  ) as HTMLInputElement;
  const next = screen.getByRole("button", {
    name: "Next",
  }) as HTMLButtonElement;
  expect(next.disabled).toBe(true);
  for (const path of [
    "../..",
    "/content/new",
    "content/../..",
    "content/a/../b",
    "content/a/./b",
    "content//new",
    "content/new/",
    "content/new\\dir",
    "content/C:/new",
    "content/" + "a".repeat(256),
    "content/folder/data.txt",
    "content/folder/data.txt/new",
  ]) {
    await fireEvent.update(input, path);
    expect(next.disabled, path).toBe(true);
    expect(screen.getByRole("alert").textContent, path).toBeTruthy();
  }
  await fireEvent.update(input, "content/new/nested");
  expect(next.disabled).toBe(false);
  expect(screen.queryByRole("alert")).toBeNull();
});
