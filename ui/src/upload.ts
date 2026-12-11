import Uppy, { type Meta } from "@uppy/core";
import XHR from "@uppy/xhr-upload";

import { getPath } from "@/client";

export function createUploader(
  accepted: (uuid: string) => void,
  options?: {
    endpoint: () => string;
    requiredName?: string;
    failureMessage?: string;
  },
) {
  const endpoint =
    options?.endpoint ?? (() => getPath() + "/information-packages/upload");
  const uppy = new Uppy<Meta, { uuid: string }>({
    onBeforeFileAdded: (file) => {
      if (options?.requiredName && file.name !== options.requiredName) {
        uppy.info(
          `The uploaded file must be named ${options.requiredName}.`,
          "error",
          8000,
        );
        return false;
      }
      return true;
    },
    restrictions: {
      maxNumberOfFiles: 1,
      minNumberOfFiles: 1,
    },
  }).use(XHR, {
    endpoint,
    allowedMetaFields: false,
    fieldName: "file",
    timeout: 0,
    // A failed HTTP response can represent an already accepted request. Never
    // transparently submit another copy; the UI offers a manual retry.
    shouldRetry: () => false,
    // Uppy rejects non-2xx responses before getResponseData runs. Read API
    // errors here so validation failures reach the user with their cause.
    onAfterResponse: (xhr) => {
      if (xhr.status !== 202) {
        let message =
          options?.failureMessage ??
          "Upload failed. Check the information packages list before retrying.";
        try {
          const body: unknown = JSON.parse(xhr.responseText);
          if (
            typeof body === "object" &&
            body !== null &&
            "message" in body &&
            typeof body.message === "string" &&
            body.message.trim().length > 0
          ) {
            const detail = body.message.trim();
            message = detail.charAt(0).toUpperCase() + detail.slice(1);
          }
        } catch {
          /* Use fallback. */
        }
        throw new Error(message);
      }
    },
    getResponseData: (xhr) => {
      const body: unknown = JSON.parse(xhr.responseText);
      if (
        typeof body !== "object" ||
        body === null ||
        !("uuid" in body) ||
        typeof body.uuid !== "string" ||
        body.uuid.length === 0
      ) {
        throw new Error(
          "Upload response is missing an information package UUID. Check the information packages list before retrying.",
        );
      }
      return { uuid: body.uuid };
    },
  });
  uppy.on("upload-success", (_file, response) => {
    if (response.body) accepted(response.body.uuid);
  });
  return { uppy, endpoint };
}

export type UpdateKind =
  "add-object" | "add-metadata" | "edit-metadata" | "modify-object";
export interface UpdateInputs {
  uuid: string;
  version: string;
  kind: UpdateKind;
  path: string;
}
export const isAddition = (kind: UpdateKind) =>
  kind === "add-object" || kind === "add-metadata";

export function createUpdateUploader(
  input: UpdateInputs,
  accepted: (uuid: string) => void,
) {
  const query = new URLSearchParams({
    kind: input.kind,
    path: input.path,
    version: input.version,
  });
  return createUploader(accepted, {
    endpoint: () =>
      `${getPath()}/information-packages/${encodeURIComponent(input.uuid)}/update?${query}`,
    requiredName: isAddition(input.kind)
      ? undefined
      : input.path.split("/").at(-1),
    failureMessage:
      "Upload failed. Check the information package status before retrying.",
  });
}
