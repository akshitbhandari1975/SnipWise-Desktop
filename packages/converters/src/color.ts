/**
 * Color conversions.
 * Applied when a snip is detected as a color (HEX / RGB / HSL string).
 *
 * Internal representation is normalized to RGB [0..255] + alpha [0..1],
 * then every output format is derived from that.
 */

/** Normalized color: the only shape these functions pass around internally. */
interface RgbColor {
  r: number; // 0..255
  g: number; // 0..255
  b: number; // 0..255
  a: number; // 0..1
}

/** Parse an arbitrary color string (hex / rgb / rgba / hsl) into normalized RGB. */
function parseColor(input: string): RgbColor {
  const s = input.trim().toLowerCase();

  // HEX: #rgb | #rrggbb | #rrggbbaa
  const hexMatch = s.match(/^#?([0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})$/);
  if (hexMatch) {
    let h = hexMatch[1];
    // Expand shorthand: #rgb -> #rrggbb.
    if (h.length === 3) {
      h = h.split("").map((c) => c + c).join("");
    }
    const r = parseInt(h.slice(0, 2), 16);
    const g = parseInt(h.slice(2, 4), 16);
    const b = parseInt(h.slice(4, 6), 16);
    const a = h.length === 8 ? parseInt(h.slice(6, 8), 16) / 255 : 1;
    return { r, g, b, a };
  }

  // RGB / RGBA.
  const rgbMatch = s.match(/^rgba?\(\s*(\d+)[,\s]+(\d+)[,\s]+(\d+)\s*(?:[,/]\s*([\d.]+))?\s*\)$/);
  if (rgbMatch) {
    return {
      r: clamp255(Number(rgbMatch[1])),
      g: clamp255(Number(rgbMatch[2])),
      b: clamp255(Number(rgbMatch[3])),
      a: rgbMatch[4] !== undefined ? clamp1(Number(rgbMatch[4])) : 1,
    };
  }

  // HSL / HSLA.
  const hslMatch = s.match(/^hsla?\(\s*([\d.]+)[,\s]+([\d.]+)%[,\s]+([\d.]+)%\s*(?:[,/]\s*([\d.]+))?\s*\)$/);
  if (hslMatch) {
    return {
      ...hslToRgb(Number(hslMatch[1]), Number(hslMatch[2]) / 100, Number(hslMatch[3]) / 100),
      a: hslMatch[4] !== undefined ? clamp1(Number(hslMatch[4])) : 1,
    };
  }

  throw new Error(`Unrecognized color format: "${input}"`);
}

/** Clamp a channel to 0..255. */
function clamp255(n: number): number {
  return Math.max(0, Math.min(255, Math.round(n)));
}
/** Clamp alpha/percent to 0..1. */
function clamp1(n: number): number {
  return Math.max(0, Math.min(1, n));
}

/** HEX -> "rgb(r, g, b)". */
export function hexToRgb(input: string): string {
  const c = parseColor(input);
  return `rgb(${c.r}, ${c.g}, ${c.b})`;
}

/** RGB -> "#rrggbb". */
export function rgbToHex(input: string): string {
  const c = parseColor(input);
  return `#${[c.r, c.g, c.b].map((v) => v.toString(16).padStart(2, "0")).join("")}`;
}

/** Any format -> "rgba(r, g, b, a)". */
export function toRgba(input: string): string {
  const c = parseColor(input);
  return `rgba(${c.r}, ${c.g}, ${c.b}, ${round2(c.a)})`;
}

/** Any format -> "hsl(h, s%, l%)". */
export function toHsl(input: string): string {
  const c = parseColor(input);
  const { h, s, l } = rgbToHsl(c.r, c.g, c.b);
  return `hsl(${Math.round(h)}, ${Math.round(s * 100)}%, ${Math.round(l * 100)}%)`;
}

/** Complementary color: hue rotated by 180deg, returned as HEX. */
export function complementary(input: string): string {
  const c = parseColor(input);
  const { h, s, l } = rgbToHsl(c.r, c.g, c.b);
  const rot = hslToRgb((h + 180) % 360, s, l);
  return `#${[rot.r, rot.g, rot.b].map((v) => v.toString(16).padStart(2, "0")).join("")}`;
}

/** Analogous colors: hue +/- 30deg, returned as two HEX codes joined by ", ". */
export function analogous(input: string): string {
  const c = parseColor(input);
  const { h, s, l } = rgbToHsl(c.r, c.g, c.b);
  const lo = hslToRgb((h + 330) % 360, s, l); // -30deg
  const hi = hslToRgb((h + 30) % 360, s, l); // +30deg
  const toHex = (rgb: RgbColor) =>
    `#${[rgb.r, rgb.g, rgb.b].map((v) => v.toString(16).padStart(2, "0")).join("")}`;
  return `${toHex(lo)}, ${toHex(hi)}`;
}

/* ----- Helpers: RGB <-> HSL ----- */

function rgbToHsl(r: number, g: number, b: number): { h: number; s: number; l: number } {
  const rn = r / 255;
  const gn = g / 255;
  const bn = b / 255;
  const max = Math.max(rn, gn, bn);
  const min = Math.min(rn, gn, bn);
  const d = max - min;
  let h = 0;
  if (d !== 0) {
    if (max === rn) h = ((gn - bn) / d) % 6;
    else if (max === gn) h = (bn - rn) / d + 2;
    else h = (rn - gn) / d + 4;
    h *= 60;
    if (h < 0) h += 360;
  }
  const l = (max + min) / 2;
  const s = d === 0 ? 0 : d / (1 - Math.abs(2 * l - 1));
  return { h, s, l };
}

function hslToRgb(h: number, s: number, l: number): RgbColor {
  const c = (1 - Math.abs(2 * l - 1)) * s;
  const hp = h / 60;
  const x = c * (1 - Math.abs((hp % 2) - 1));
  let r1 = 0;
  let g1 = 0;
  let b1 = 0;
  if (hp >= 0 && hp < 1) [r1, g1, b1] = [c, x, 0];
  else if (hp < 2) [r1, g1, b1] = [x, c, 0];
  else if (hp < 3) [r1, g1, b1] = [0, c, x];
  else if (hp < 4) [r1, g1, b1] = [0, x, c];
  else if (hp < 5) [r1, g1, b1] = [x, 0, c];
  else if (hp < 6) [r1, g1, b1] = [c, 0, x];
  const m = l - c / 2;
  return { r: clamp255((r1 + m) * 255), g: clamp255((g1 + m) * 255), b: clamp255((b1 + m) * 255), a: 1 };
}

/** Round to 2 decimals (used for alpha). */
function round2(n: number): number {
  return Math.round(n * 100) / 100;
}
