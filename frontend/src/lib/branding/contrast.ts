/** Dark text used on light brand colours (the set-up aside's ink). */
export const DARK_TEXT = "#0a0d0b";
export const LIGHT_TEXT = "#ffffff";

/** RGB channels (0..255) of a `#rgb` or `#rrggbb` colour; null otherwise. */
export function parseHex(color: string): [number, number, number] | null {
  const m = /^#?([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(color.trim());
  if (!m) return null;
  const hex =
    m[1].length === 3
      ? m[1]
          .split("")
          .map((c) => c + c)
          .join("")
      : m[1];
  return [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16)) as [
    number,
    number,
    number,
  ];
}

/** WCAG relative luminance of a `#rgb` / `#rrggbb` colour. */
export function luminance(color: string): number | null {
  const rgb = parseHex(color);
  if (!rgb) return null;
  const [r, g, b] = rgb.map((v) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** WCAG contrast ratio of two colours (1..21); null if either is not hex. */
export function contrastRatio(a: string, b: string): number | null {
  const la = luminance(a);
  const lb = luminance(b);
  if (la === null || lb === null) return null;
  const [hi, lo] = la > lb ? [la, lb] : [lb, la];
  return (hi + 0.05) / (lo + 0.05);
}

/**
 * Text colour for content drawn on `background` (a customer's brand colour,
 * CF-270 C13): white, unless dark text reads better. Colours that are not
 * hex keep white, as before.
 */
export function readableText(background: string): string {
  const onLight = contrastRatio(background, LIGHT_TEXT);
  const onDark = contrastRatio(background, DARK_TEXT);
  if (onLight === null || onDark === null) return LIGHT_TEXT;
  return onDark > onLight ? DARK_TEXT : LIGHT_TEXT;
}
