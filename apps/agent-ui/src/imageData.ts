// Convert a canvas/QR data URL without a network fetch. The embedded page's
// connect-src policy intentionally allows only the authenticated local agent.
export function pngDataUrlToBlob(dataUrl: string): Blob {
  const prefix = "data:image/png;base64,";
  if (!dataUrl.startsWith(prefix)) throw new Error("Expected a PNG image result.");
  const encoded = dataUrl.slice(prefix.length);
  if (!encoded || encoded.length > 28 * 1024 * 1024) throw new Error("Image is too large to copy.");
  const bytes = Uint8Array.from(atob(encoded), character => character.charCodeAt(0));
  return new Blob([bytes.buffer as ArrayBuffer], { type: "image/png" });
}
