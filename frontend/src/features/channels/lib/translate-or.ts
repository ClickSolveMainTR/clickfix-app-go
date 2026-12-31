/**
 * A translation, or `fallback` when the key has no text. `t` has no default
 * value of its own: a missing key comes back as the key.
 */
export function translateOr(
  t: (key: string) => string,
  key: string,
  fallback: string,
) {
  const text = t(key);
  return text === key ? fallback : text;
}
