/**
 * URL conversions.
 * Applied when a snip is detected as a link.
 */
import QRCode from "qrcode";

/** Generate a QR code for the URL and return it as a PNG data URL. */
export async function urlToQrCode(input: string): Promise<string> {
  // `toDataURL` renders synchronously-ish but is typed async; keep the await.
  return QRCode.toDataURL(input.trim(), { margin: 1, width: 320 });
}

/** percent-encode special characters for safe URL transmission. */
export function urlEncode(input: string): string {
  return encodeURIComponent(input.trim());
}

/** Decode an encoded URL string. */
export function urlDecode(input: string): string {
  return decodeURIComponent(input.trim());
}

/**
 * Parse a URL into its components and return formatted JSON.
 * Extracts protocol, host, path, query params, hash.
 */
export function parseUrl(input: string): string {
  const u = new URL(input.trim());
  // `URL` already separates search params; turn them into a plain object.
  const params: Record<string, string> = {};
  u.searchParams.forEach((value, key) => {
    params[key] = value;
  });
  return JSON.stringify(
    {
      protocol: u.protocol,
      username: u.username || null,
      host: u.host || null,
      hostname: u.hostname || null,
      port: u.port || null,
      pathname: u.pathname || null,
      query: params,
      hash: u.hash || null,
      href: u.href,
    },
    null,
    2,
  );
}
