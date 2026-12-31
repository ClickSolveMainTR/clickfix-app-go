import { cn } from "@/lib/utils";

import { BrandSvg, type BrandLogoProps } from "./brand-svg";

/**
 * Messora icon, as Messora supplied it (messora-app-go issue 263): a speech
 * bubble with an "m" and a green dot. The bubble is #3B4CCA on light
 * surfaces and #5B6BF0 on dark ones; the geometry is never changed.
 */
export function MessoraLogo({
  tone = "auto",
  className,
  ...props
}: BrandLogoProps) {
  return (
    <BrandSvg
      name="Messora"
      viewBox="0 0 64 64"
      tone={tone}
      className={className}
      {...props}
    >
      <path
        d="M14 6h36a10 10 0 0 1 10 10v24a10 10 0 0 1-10 10H26l-12 9v-9a10 10 0 0 1-10-10V16A10 10 0 0 1 14 6z"
        className={cn(
          tone === "dark" && "fill-[#5B6BF0]",
          tone === "light" && "fill-[#3B4CCA]",
          tone === "auto" && "fill-[#3B4CCA] dark:fill-[#5B6BF0]",
        )}
      />
      <path
        d="M19 39V24a5 5 0 0 1 10 0v15M29 24a5 5 0 0 1 10 0v15M39 24a5 5 0 0 1 6-4.9"
        fill="none"
        stroke="#FFF"
        strokeWidth="4.5"
        strokeLinecap="round"
      />
      <circle cx="47" cy="17" r="4" fill="#2DD4A7" />
    </BrandSvg>
  );
}
