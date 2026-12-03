/**
 * Converter unit tests.
 * Covers the trickiest pure functions: case conversion (tokenization),
 * base64 unicode round-trip, color math round-trips, CSV round-trip.
 */
import { describe, it, expect } from "bun:test";
import {
  toCamelCase,
  toPascalCase,
  toSnakeCase,
  toKebabCase,
  toConstCase,
  base64Encode,
  base64Decode,
  markdownToHtml,
  htmlToMarkdown,
} from "../src/text.js";
import { jsonToCsv, csvToJson, beautifyJson, minifyJson } from "../src/code.js";
import { hexToRgb, rgbToHex, toRgba, complementary } from "../src/color.js";

describe("text: case conversions", () => {
  it("tokenizes mixed input into camelCase", () => {
    expect(toCamelCase("hello world")).toBe("helloWorld");
    expect(toCamelCase("PascalCaseInput")).toBe("pascalCaseInput");
    expect(toCamelCase("snake_case-input")).toBe("snakeCaseInput");
  });
  it("produces PascalCase", () => {
    expect(toPascalCase("hello world")).toBe("HelloWorld");
  });
  it("produces snake_case", () => {
    expect(toSnakeCase("helloWorld foo-bar")).toBe("hello_world_foo_bar");
  });
  it("produces kebab-case", () => {
    expect(toKebabCase("HelloWorld")).toBe("hello-world");
  });
  it("produces CONST_CASE", () => {
    expect(toConstCase("hello world")).toBe("HELLO_WORLD");
  });
});

describe("text: base64 round-trip is unicode-safe", () => {
  it("encodes and decodes emoji / accents back to original", () => {
    const original = "héllo 🌟 world";
    const encoded = base64Encode(original);
    expect(base64Decode(encoded)).toBe(original);
  });
});

describe("text: markdown", () => {
  it("converts markdown to html", () => {
    expect(markdownToHtml("# Title").trim()).toBe("<h1>Title</h1>");
  });
  it("converts html back to markdown", () => {
    expect(htmlToMarkdown("<h1>Title</h1>").trim()).toBe("# Title");
  });
});

describe("code: json formatting", () => {
  it("beautifies minified json", () => {
    expect(beautifyJson('{"a":1}')).toBe('{\n  "a": 1\n}');
  });
  it("minifies beautified json", () => {
    expect(minifyJson('{\n  "a": 1\n}')).toBe('{"a":1}');
  });
});

describe("code: csv round-trip", () => {
  it("json -> csv -> json preserves the data", () => {
    const json = JSON.stringify([
      { name: "Ada", role: "engineer" },
      { name: "Lin", role: "designer" },
    ]);
    const csv = jsonToCsv(json);
    const back = csvToJson(csv);
    expect(JSON.parse(back)).toEqual([
      { name: "Ada", role: "engineer" },
      { name: "Lin", role: "designer" },
    ]);
  });
  it("handles commas and quotes in csv fields", () => {
    const json = JSON.stringify([{ note: 'hello, "world"' }]);
    const csv = jsonToCsv(json);
    expect(csv).toContain('"hello, ""world"""');
    const back = JSON.parse(csvToJson(csv));
    expect(back[0].note).toBe('hello, "world"');
  });
});

describe("color conversions", () => {
  it("converts hex -> rgb", () => {
    expect(hexToRgb("#ff0000")).toBe("rgb(255, 0, 0)");
  });
  it("converts rgb -> hex (round-trip)", () => {
    expect(rgbToHex("rgb(255, 0, 0)")).toBe("#ff0000");
  });
  it("converts hex -> rgba with full opacity by default", () => {
    expect(toRgba("#00ff00")).toBe("rgba(0, 255, 0, 1)");
  });
  it("complementary of red is cyan-ish", () => {
    // red (#ff0000) hue 0 -> +180 -> cyan (#00ffff)
    expect(complementary("#ff0000")).toBe("#00ffff");
  });
});
