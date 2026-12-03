/**
 * @snipwise/converters
 * ------------------------------------------------------------------
 * Pure conversion functions for Snipwise.
 *
 * Rules every converter follows:
 *  - Pure: `(input, options?) -> output`. No DB, no IPC, no globals.
 *  - Synchronous where possible. The only async converters are ones that
 *    produce a binary artifact (QR png, image export) and they still take a
 *    string in and return a typed payload out.
 *  - Throw on genuinely invalid input (so the UI can show an error) but
 *    never silently mutate.
 *
 * The UI imports `CONVERSIONS` (the catalog) and dispatches by id.
 * ------------------------------------------------------------------
 */

export * from "./text.js";
export * from "./url.js";
export * from "./code.js";
export * from "./color.js";
export * from "./image.js";
export { CONVERSIONS, conversionsForType, findConversion } from "./registry.js";
export type {
  ConversionDef,
  ConversionCategory,
  ConversionId,
  ConvertFn,
} from "./registry.js";
