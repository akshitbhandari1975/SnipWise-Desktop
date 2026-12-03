/**
 * Code conversions (JSON/YAML/CSV).
 * Applied to code snips (along with all Text conversions).
 */
import yaml from "js-yaml";

/* ----- JSON <-> YAML ----- */

/** Pretty-print JSON -> YAML. */
export function jsonToYaml(input: string): string {
  const data = JSON.parse(input);
  return yaml.dump(data, { indent: 2, lineWidth: 100 });
}

/** YAML -> pretty-printed JSON. */
export function yamlToJson(input: string): string {
  const data = yaml.load(input);
  return JSON.stringify(data, null, 2);
}

/* ----- JSON formatting ----- */

/** Beautify (pretty-print) JSON. */
export function beautifyJson(input: string): string {
  return JSON.stringify(JSON.parse(input), null, 2);
}

/** Minify JSON to a single line. */
export function minifyJson(input: string): string {
  return JSON.stringify(JSON.parse(input));
}

/** Sort object keys recursively, then pretty-print. */
export function sortJsonKeys(input: string): string {
  return JSON.stringify(sortKeys(JSON.parse(input)), null, 2);
}

/** Recursively sort an object's keys. Arrays are preserved in order. */
function sortKeys(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(sortKeys);
  if (value && typeof value === "object") {
    return Object.keys(value as Record<string, unknown>)
      .sort()
      .reduce<Record<string, unknown>>((acc, key) => {
        acc[key] = sortKeys((value as Record<string, unknown>)[key]);
        return acc;
      }, {});
  }
  return value;
}

/* ----- JSON <-> CSV ----- */

/**
 * JSON (array of flat objects) -> CSV.
 * The first row is the header (object keys unioned in encounter order).
 */
export function jsonToCsv(input: string): string {
  const data = JSON.parse(input);
  if (!Array.isArray(data)) {
    throw new Error("JSON -> CSV expects an array of objects.");
  }
  if (data.length === 0) return "";

  // Collect headers preserving first-seen order across all rows.
  const headers: string[] = [];
  for (const row of data as Record<string, unknown>[]) {
    for (const key of Object.keys(row)) {
      if (!headers.includes(key)) headers.push(key);
    }
  }

  const escape = (val: unknown): string => {
    const s = val == null ? "" : String(val);
    // Quote if it contains comma, quote or newline; double internal quotes.
    return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
  };

  const lines = [headers.join(",")];
  for (const row of data as Record<string, unknown>[]) {
    lines.push(headers.map((h) => escape(row[h])).join(","));
  }
  return lines.join("\n");
}

/** CSV -> JSON (array of objects). */
export function csvToJson(input: string): string {
  const rows = parseCsv(input);
  if (rows.length < 2) return "[]";
  const [header, ...body] = rows;
  const out = body.map((row) => {
    const obj: Record<string, string> = {};
    header.forEach((h, i) => {
      obj[h] = row[i] ?? "";
    });
    return obj;
  });
  return JSON.stringify(out, null, 2);
}

/**
 * Tiny CSV parser handling quoted fields, embedded commas and newlines.
 * (Avoids pulling in a dedicated csv dependency for the MVP.)
 */
function parseCsv(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let field = "";
  let inQuotes = false;

  for (let i = 0; i < text.length; i++) {
    const char = text[i];

    if (inQuotes) {
      if (char === '"') {
        if (text[i + 1] === '"') {
          // Escaped quote inside a quoted field.
          field += '"';
          i++;
        } else {
          inQuotes = false;
        }
      } else {
        field += char;
      }
    } else {
      if (char === '"') {
        inQuotes = true;
      } else if (char === ",") {
        row.push(field);
        field = "";
      } else if (char === "\n" || char === "\r") {
        // Handle CRLF by skipping a following \n.
        if (char === "\r" && text[i + 1] === "\n") i++;
        row.push(field);
        rows.push(row);
        row = [];
        field = "";
      } else {
        field += char;
      }
    }
  }
  // Flush trailing field/row if any content remains.
  if (field.length > 0 || row.length > 0) {
    row.push(field);
    rows.push(row);
  }
  return rows.filter((r) => r.length > 0 && !(r.length === 1 && r[0] === ""));
}
