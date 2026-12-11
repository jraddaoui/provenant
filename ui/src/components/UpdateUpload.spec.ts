// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0
import { mount } from "@vue/test-utils";
import { expect, it, vi } from "vitest";
import { nextTick } from "vue";

import UpdateUpload from "@/components/UpdateUpload.vue";
import type { createUpdateUploader } from "@/upload";

it.each([
  [400, '{"message":"destination already exists"}', false],
  [409, '{"message":"the current version changed"}', false],
  [503, '{"message":"update start unresolved"}', true],
  [0, "", true],
  [202, "{}", true],
])(
  "shows status-check advice only for an uncertain upload (%s)",
  async (status, body, showAdvice) => {
    vi.spyOn(XMLHttpRequest.prototype, "send").mockImplementation(function (
      this: XMLHttpRequest,
    ) {
      Object.defineProperties(this, {
        status: { value: status },
        responseText: { value: body },
      });
      queueMicrotask(() =>
        this.dispatchEvent(new ProgressEvent(status === 0 ? "error" : "load")),
      );
    });
    const wrapper = mount(UpdateUpload, {
      props: {
        uuid: "one",
        version: "v7",
        kind: "add-metadata",
        path: "metadata",
      },
      global: { stubs: { Dashboard: true } },
    });
    const uppy = wrapper
      .findComponent({ name: "Dashboard" })
      .props("uppy") as ReturnType<typeof createUpdateUploader>["uppy"];
    uppy.addFile({ name: "more.json", data: new Blob(["{}"]) });
    await uppy.upload();
    await nextTick();
    const alert = wrapper.get('[role="alert"]');
    expect(alert.find("a").exists()).toBe(showAdvice);
    if (showAdvice) {
      expect(alert.get("a").attributes("href")).toBe(
        "/information-packages/one",
      );
    } else {
      expect(alert.text()).toBe(
        status === 400
          ? "Destination already exists"
          : "The current version changed",
      );
    }
  },
);
