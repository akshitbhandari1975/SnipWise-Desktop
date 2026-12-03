/**
 * Image conversions.
 *
 * Unlike the other categories, image conversions don't transform text —
 * they re-encode the snip's image asset to PNG / JPG / WebP and trigger a
 * download. The embedded WebView2 frontend downloads the resulting data URL.
 *
 * Format support note: WebP/JPG encoding depends on the platform's canvas
 * implementation. PNG is universally available.
 */

export type ImageExportFormat = "png" | "jpeg" | "webp";

export interface ImageExportResult {
  /** data: URL of the converted image. */
  dataUrl: string;
  /** Canonical extension for the suggested filename. */
  ext: string;
  /** MIME type. */
  mimeType: string;
}

/**
 * Re-encode a source image URL into the requested format using a
 * detached <canvas>. Returns the new data URL + metadata.
 */
export async function exportImage(
  sourceDataUrl: string,
  format: ImageExportFormat,
  quality = 0.92,
): Promise<ImageExportResult> {
  // Decode the source into an <img> element.
  const img = await loadImage(sourceDataUrl);

  // Draw onto a canvas of the same dimensions.
  const canvas = document.createElement("canvas");
  canvas.width = img.naturalWidth || img.width;
  canvas.height = img.naturalHeight || img.height;
  const ctx = canvas.getContext("2d");
  if (!ctx) throw new Error("Could not get 2D canvas context.");
  ctx.drawImage(img, 0, 0);

  // JPEG can't carry transparency — paint a white background first so
  // transparent regions don't turn black.
  if (format === "jpeg") {
    ctx.save();
    ctx.globalCompositeOperation = "destination-over";
    ctx.fillStyle = "#ffffff";
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.restore();
  }

  const mimeType = format === "png" ? "image/png" : format === "jpeg" ? "image/jpeg" : "image/webp";
  const ext = format === "png" ? "png" : format === "jpeg" ? "jpg" : "webp";
  const dataUrl = canvas.toDataURL(mimeType, quality);
	if (!dataUrl.startsWith(`data:${mimeType};`)) {
		throw new Error(`${format.toUpperCase()} export is unavailable in this WebView.`);
	}

  return { dataUrl, ext, mimeType };
}

/** Load a data URL into an HTMLImageElement (await-able). */
function loadImage(src: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const img = new Image();
    img.onload = () => resolve(img);
    img.onerror = () => reject(new Error("Failed to decode source image."));
    img.src = src;
  });
}
