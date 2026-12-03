import { expect, test } from "bun:test";
import { pngDataUrlToBlob } from "../src/imageData";
import { urlToQrCode } from "@snipwise/converters";

test("decodes a PNG result locally for the native clipboard bridge", async () => {
  const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVQIHWP4z8DwHwAFgAI/ScL/nwAAAABJRU5ErkJggg==";
  const blob = pngDataUrlToBlob(`data:image/png;base64,${png}`);
  expect(blob.type).toBe("image/png");
  expect(new Uint8Array(await blob.arrayBuffer()).slice(0, 8)).toEqual(new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10]));
});

test("rejects non-PNG conversion output before writing the clipboard", () => {
  expect(() => pngDataUrlToBlob("data:image/jpeg;base64,AA==")).toThrow("Expected a PNG");
});

test("passes an actual QR conversion to the native PNG writer", async () => {
  const result = await urlToQrCode("https://example.com/");
  const blob = pngDataUrlToBlob(result);
  expect(blob.type).toBe("image/png");
  expect(blob.size).toBeGreaterThan(100);
});
