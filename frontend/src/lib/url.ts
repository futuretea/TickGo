/** Reports whether rawURL points to a non-loopback cleartext HTTP endpoint. */
export function checkInsecureRemoteHTTP(rawURL: string): boolean {
  try {
    const u = new URL(rawURL.trim());
    if (u.protocol !== "http:") return false;
    const host = u.hostname.toLowerCase();
    return host !== "localhost" && host !== "127.0.0.1" && host !== "::1" && host !== "[::1]";
  } catch {
    return false;
  }
}
