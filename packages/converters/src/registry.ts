/**
 * Conversion catalog.
 *
 * The UI iterates this list to build its per-type conversion menus.
 * Each entry binds a stable id to its implementation so user-saved
 * conversion history (the `conversions` table) stays resolvable across
 * versions of the app.
 */
import type { SnipType } from "./types";

import {
  markdownToHtml,
  htmlToMarkdown,
  toUpperCase,
  toLowerCase,
  toTitleCase,
  toCamelCase,
  toPascalCase,
  toSnakeCase,
  toKebabCase,
  toConstCase,
  base64Encode,
  base64Decode,
} from "./text.js";
import {
  urlToQrCode,
  urlEncode,
  urlDecode,
  parseUrl,
} from "./url.js";
import {
  jsonToYaml,
  yamlToJson,
  beautifyJson,
  minifyJson,
  sortJsonKeys,
  jsonToCsv,
  csvToJson,
} from "./code.js";
import {
  hexToRgb,
  rgbToHex,
  toHsl,
  complementary,
  analogous,
} from "./color.js";
import { exportImage } from "./image.js";

/** Categories shown as section headings in the conversion panel. */
export type ConversionCategory =
  | "Text"
  | "URL"
  | "Code"
  | "Color"
  | "Image";

/** Every converter carries a stable id (saved in conversion history). */
export type ConversionId =
  | "text.md-to-html"
  | "text.html-to-markdown"
  | "text.to-uppercase"
  | "text.to-lowercase"
  | "text.to-title-case"
  | "text.to-camel-case"
  | "text.to-pascal-case"
  | "text.to-snake-case"
  | "text.to-kebab-case"
  | "text.to-constant-case"
  | "text.to-base64"
  | "text.from-base64"
  | "url.generate-qr"
  | "url.url-encode"
  | "url.url-decode"
  | "url.parse-url"
  | "code.json-to-yaml"
  | "code.yaml-to-json"
  | "code.json-beautify"
  | "code.json-minify"
  | "code.json-sort-keys"
  | "code.json-to-csv"
  | "code.csv-to-json"
  | "color.to-hex"
  | "color.to-rgb"
  | "color.to-hsl"
  | "color.complementary"
  | "color.analogous"
  | "image.export-png"
  | "image.export-jpg"
  | "image.export-webp";

/** A converter's runtime contract. Input string in, output string out. */
export type ConvertFn = (input: string) => string | Promise<string>;

/**
 * Static descriptor for a single conversion.
 * `appliesTo` lists which snip types may offer it in their menu:
 *  - code gets all Text conversions too (per PRD).
 *  - color conversions only on color snips.
 */
export interface ConversionDef {
  id: ConversionId;
  label: string;
  category: ConversionCategory;
  appliesTo: SnipType[];
  /** The actual function. Image/QR return a data URL string so the contract stays uniform. */
  run: ConvertFn;
}

/**
 * The full catalog. Order within a category is the order shown in the UI.
 */
export const CONVERSIONS: ConversionDef[] = [
  // ---- Text ----
  { id: "text.md-to-html", label: "Markdown → HTML", category: "Text", appliesTo: ["text", "code"], run: markdownToHtml },
  { id: "text.html-to-markdown", label: "HTML → Markdown", category: "Text", appliesTo: ["text", "code"], run: htmlToMarkdown },
  { id: "text.to-uppercase", label: "UPPERCASE", category: "Text", appliesTo: ["text", "code"], run: toUpperCase },
  { id: "text.to-lowercase", label: "lowercase", category: "Text", appliesTo: ["text", "code"], run: toLowerCase },
  { id: "text.to-title-case", label: "Title Case", category: "Text", appliesTo: ["text", "code"], run: toTitleCase },
  { id: "text.to-camel-case", label: "camelCase", category: "Text", appliesTo: ["text", "code"], run: toCamelCase },
  { id: "text.to-pascal-case", label: "PascalCase", category: "Text", appliesTo: ["text", "code"], run: toPascalCase },
  { id: "text.to-snake-case", label: "snake_case", category: "Text", appliesTo: ["text", "code"], run: toSnakeCase },
  { id: "text.to-kebab-case", label: "kebab-case", category: "Text", appliesTo: ["text", "code"], run: toKebabCase },
  { id: "text.to-constant-case", label: "CONST_CASE", category: "Text", appliesTo: ["text", "code"], run: toConstCase },
  { id: "text.to-base64", label: "Base64 Encode", category: "Text", appliesTo: ["text", "code"], run: base64Encode },
  { id: "text.from-base64", label: "Base64 Decode", category: "Text", appliesTo: ["text", "code"], run: base64Decode },

  // ---- URL ----
  { id: "url.generate-qr", label: "QR Code", category: "URL", appliesTo: ["link"], run: async (url) => await urlToQrCode(url) },
  { id: "url.url-encode", label: "URL Encode", category: "URL", appliesTo: ["link"], run: urlEncode },
  { id: "url.url-decode", label: "URL Decode", category: "URL", appliesTo: ["link"], run: urlDecode },
  { id: "url.parse-url", label: "Parse URL", category: "URL", appliesTo: ["link"], run: (url) => parseUrl(url) },

  // ---- Code ----
  { id: "code.json-to-yaml", label: "JSON → YAML", category: "Code", appliesTo: ["code"], run: jsonToYaml },
  { id: "code.yaml-to-json", label: "YAML → JSON", category: "Code", appliesTo: ["code"], run: yamlToJson },
  { id: "code.json-beautify", label: "Beautify JSON", category: "Code", appliesTo: ["code"], run: beautifyJson },
  { id: "code.json-minify", label: "Minify JSON", category: "Code", appliesTo: ["code"], run: minifyJson },
  { id: "code.json-sort-keys", label: "Sort JSON Keys", category: "Code", appliesTo: ["code"], run: sortJsonKeys },
  { id: "code.json-to-csv", label: "JSON → CSV", category: "Code", appliesTo: ["code"], run: jsonToCsv },
  { id: "code.csv-to-json", label: "CSV → JSON", category: "Code", appliesTo: ["code"], run: csvToJson },

  // ---- Color ----
  { id: "color.to-hex", label: "To HEX", category: "Color", appliesTo: ["color"], run: rgbToHex },
  { id: "color.to-rgb", label: "To RGB", category: "Color", appliesTo: ["color"], run: hexToRgb },
  { id: "color.to-hsl", label: "To HSL", category: "Color", appliesTo: ["color"], run: toHsl },
  { id: "color.complementary", label: "Complementary", category: "Color", appliesTo: ["color"], run: complementary },
  { id: "color.analogous", label: "Analogous", category: "Color", appliesTo: ["color"], run: analogous },

  // ---- Image ----
  // The input is the agent's authenticated image asset URL. Every registry
  // entry now performs its conversion rather than displaying a placeholder.
  { id: "image.export-png", label: "Export PNG", category: "Image", appliesTo: ["image"], run: async (url) => (await exportImage(url, "png")).dataUrl },
  { id: "image.export-jpg", label: "Export JPG", category: "Image", appliesTo: ["image"], run: async (url) => (await exportImage(url, "jpeg")).dataUrl },
  { id: "image.export-webp", label: "Export WebP", category: "Image", appliesTo: ["image"], run: async (url) => (await exportImage(url, "webp")).dataUrl },
];

/** Convenience: list conversions available for a given snip type. */
export function conversionsForType(type: SnipType): ConversionDef[] {
  return CONVERSIONS.filter((c) => c.appliesTo.includes(type));
}

/** Look up a converter by id (used when replaying saved conversion history). */
export function findConversion(id: ConversionId): ConversionDef | undefined {
  return CONVERSIONS.find((c) => c.id === id);
}
