import { expect, it, vi } from "vitest";

import { createUpdateUploader, createUploader } from "@/upload";

it.each([
  "add-object",
  "add-metadata",
  "edit-metadata",
  "modify-object",
] as const)(
  "submits one unrestricted file with the %s inputs",
  async (kind) => {
    mockUploadResponse(202, JSON.stringify({ uuid: "one" }));
    const accepted = vi.fn();
    const { uppy, endpoint } = createUpdateUploader(
      {
        uuid: "one",
        version: "v2",
        kind,
        path: kind.startsWith("add-") ? "folder" : "folder/data.unknown",
      },
      accepted,
    );
    try {
      const url = new URL(endpoint(), "http://localhost");
      expect(url.pathname).toBe("/api/information-packages/one/update");
      expect(url.searchParams.get("kind")).toBe(kind);
      expect(url.searchParams.get("version")).toBe("v2");
      if (!kind.startsWith("add-"))
        expect(() =>
          uppy.addFile({ name: "wrong.txt", data: new Blob(["wrong"]) }),
        ).toThrow();
      uppy.addFile({
        name: "data.unknown",
        type: "application/x-custom",
        data: new Blob(["bytes"]),
      });
      expect(() =>
        uppy.addFile({ name: "second.bin", data: new Blob(["bytes"]) }),
      ).toThrow();
      const result = await uppy.upload();
      expect(result?.successful).toHaveLength(1);
      expect(accepted).toHaveBeenCalledExactlyOnceWith("one");
    } finally {
      uppy.destroy();
    }
  },
);

function mockUploadResponse(status: number, responseText: string) {
  vi.spyOn(XMLHttpRequest.prototype, "send").mockImplementation(function (
    this: XMLHttpRequest,
  ) {
    Object.defineProperties(this, {
      status: { value: status },
      responseText: { value: responseText },
    });
    queueMicrotask(() => this.dispatchEvent(new ProgressEvent("load")));
  });
}

it.each([
  [
    400,
    JSON.stringify({
      message: 'destination "metadata/more.json" already exists',
    }),
    'Destination "metadata/more.json" already exists',
  ],
  [
    409,
    JSON.stringify({
      message:
        "the current version changed; reload the information package before updating",
    }),
    "The current version changed; reload the information package before updating",
  ],
  [
    502,
    "<html>Bad gateway</html>",
    "Upload failed. Check the information package status before retrying.",
  ],
  [
    400,
    "null",
    "Upload failed. Check the information package status before retrying.",
  ],
])(
  "shows the API error or fallback for a rejected update (%s)",
  async (status, body, message) => {
    mockUploadResponse(status, body);
    const accepted = vi.fn();
    const failed = vi.fn();
    const { uppy } = createUpdateUploader(
      { uuid: "one", version: "v7", kind: "add-metadata", path: "metadata" },
      accepted,
    );
    uppy.on("upload-error", (_file, error) => failed(error.message));
    try {
      uppy.addFile({ name: "more.json", data: new Blob(["{}"]) });
      const result = await uppy.upload();
      expect(result?.failed).toHaveLength(1);
      expect(accepted).not.toHaveBeenCalled();
      expect(failed).toHaveBeenCalledExactlyOnceWith(message);
      expect(XMLHttpRequest.prototype.send).toHaveBeenCalledTimes(1);
    } finally {
      uppy.destroy();
    }
  },
);

it("passes the accepted information package UUID to the caller after upload", async () => {
  const uuid = "5f23dba4-d259-4437-89eb-a133bd38af5f";
  mockUploadResponse(202, JSON.stringify({ uuid }));
  const accepted = vi.fn();
  const { uppy } = createUploader(accepted);
  try {
    uppy.addFile({
      name: "a.tar",
      type: "application/x-tar",
      data: new Blob(["bytes"]),
    });
    const result = await uppy.upload();
    expect(result?.successful).toHaveLength(1);
    expect(accepted).toHaveBeenCalledExactlyOnceWith(uuid);
  } finally {
    uppy.destroy();
  }
});

it.each([
  [202, "{}"],
  [202, '{"uuid":""}'],
  [202, '{"uuid":123}'],
  [202, "invalid JSON"],
  [200, '{"uuid":"unexpected-status"}'],
  [500, '{"message":"Upload failed"}'],
])(
  "does not redirect for an unusable upload response (%s, %s)",
  async (status, body) => {
    mockUploadResponse(status, body);
    const accepted = vi.fn();
    const { uppy } = createUploader(accepted);
    try {
      uppy.addFile({
        name: "a.tar",
        type: "application/x-tar",
        data: new Blob(["bytes"]),
      });
      const result = await uppy.upload();
      expect(result?.failed).toHaveLength(1);
      expect(accepted).not.toHaveBeenCalled();
    } finally {
      uppy.destroy();
    }
  },
);

it("accepts broad formats but rejects a second file", () => {
  const { uppy } = createUploader(() => {});
  try {
    uppy.addFile({
      name: "archive.tar.br",
      type: "application/octet-stream",
      data: new Blob(["bytes"]),
    });
    expect(() =>
      uppy.addFile({ name: "second.rar", data: new Blob(["bytes"]) }),
    ).toThrow();
    expect(uppy.getFiles()).toHaveLength(1);
  } finally {
    uppy.destroy();
  }
});
