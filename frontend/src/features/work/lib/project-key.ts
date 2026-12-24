/** Same rule as the API: 2-10 characters, A-Z and 0-9, starts with a letter. */
export const PROJECT_KEY_PATTERN = /^[A-Z][A-Z0-9]{1,9}$/;

const WORD_LIMIT = 5;

/** Plain upper case ASCII, whatever the browser locale is (`ı` and `İ` are `I`). */
function toAscii(text: string) {
  return text
    .replace(/ı/g, "i")
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toUpperCase();
}

/** What the user types in the key field, reduced to the allowed characters. */
export function normalizeProjectKey(value: string) {
  return toAscii(value)
    .replace(/[^A-Z0-9]/g, "")
    .slice(0, 10);
}

/**
 * Key suggested from the project name: initials of several words
 * ("Mobil Uygulama" is MU), the first three letters of one ("Mobil" is MOB).
 * Empty when the name gives no valid key.
 */
export function suggestProjectKey(name: string) {
  const words = toAscii(name)
    .split(/[^A-Z0-9]+/)
    .filter(Boolean);
  const key =
    words.length > 1
      ? words
          .slice(0, WORD_LIMIT)
          .map((word) => word[0])
          .join("")
      : (words[0] ?? "").slice(0, 3);
  return PROJECT_KEY_PATTERN.test(key) ? key : "";
}
