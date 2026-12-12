/** Names a stored file's revision in its URLs, so a changed file gets new ones. */
export function assetRevision(fingerprint: string, sizeBytes: number | null) {
  return `${fingerprint}:${sizeBytes ?? "unknown"}`;
}

/**
 * The long side of a screen preview the server makes: it scales an image into
 * a box of this side, so the preview's long side is exactly the box. The
 * server answers with the image itself when it already fits the box, is
 * animated, or cannot be scaled, so a "preview" of any other size is the whole
 * image.
 */
const screenPreviewSide = 2048;

/** Reports a screen preview that is the image itself, so it has the image's size and no larger copy to load. */
export function isWholeImagePreview(width: number, height: number) {
  return Math.max(width, height) !== screenPreviewSide;
}

/**
 * The downscaled JPEGs the server makes of a stored image: a tile for galleries
 * and a screen-sized preview for the viewer. An animated GIF keeps no preview,
 * so the viewer plays the file itself.
 */
export function storedImageURLs(locationId: number, fileName: string, revision = "") {
  const url = (size: "tile" | "screen") =>
    `/api/media/${locationId}/thumbnail?size=${size}${revision ? `&v=${encodeURIComponent(revision)}` : ""}`;
  const animated = fileName.toLowerCase().endsWith(".gif");
  return { imageTileUrl: url("tile"), ...(animated ? {} : { imagePreviewUrl: url("screen") }) };
}
