"use client";

import { ArrowUpRight, Check } from "lucide-react";

import { AppMark } from "@/components/brand";
import { BrandLogo } from "@/components/brand-logos";

import { useLanding } from "./landing-context";
import { Reveal, SectionHeading } from "./section";

/** Messora's site; the link carries where the visitor came from. */
const MESSORA_SITE = "https://messora.tech/?ref=clickfix";

const POINTS = ["shared", "pause", "campaigns"] as const;

/**
 * WhatsApp through Messora (MCF-4). Shown only while the server has the
 * channel turned on (MESSORA_CHANNEL_ENABLED). Free in ClickFix; the copy
 * always says that messaging needs a paid Messora plan.
 */
export function MessoraBand() {
  const { t } = useLanding();

  return (
    <section
      id="messora"
      aria-labelledby="messora-title"
      className="relative scroll-mt-20 py-20 sm:py-24"
    >
      <div className="mx-auto grid max-w-7xl items-center gap-12 px-4 sm:px-6 lg:grid-cols-2">
        <div id="messora-title" className="min-w-0">
          <SectionHeading
            eyebrow={t("landing.messora.eyebrow")}
            title={t("landing.messora.title")}
            lead={t("landing.messora.lead")}
          />
          <Reveal>
            <ul className="mt-8 space-y-3">
              {POINTS.map((key) => (
                <li
                  key={key}
                  className="flex gap-3 text-sm leading-relaxed text-white/70"
                >
                  <Check
                    className="mt-0.5 size-4 shrink-0 text-[#7DFF86]"
                    aria-hidden
                  />
                  {t(`landing.messora.point_${key}`)}
                </li>
              ))}
            </ul>
            <p className="mt-6 text-sm text-white/55">
              {t("landing.messora.price")}
            </p>
            <a
              href={MESSORA_SITE}
              target="_blank"
              rel="noopener"
              className="mt-6 inline-flex items-center gap-1.5 rounded-full border border-white/15 px-4 py-2 text-sm font-medium text-white transition hover:border-white/35"
            >
              {t("landing.messora.cta")}
              <ArrowUpRight className="size-4" aria-hidden />
            </a>
          </Reveal>
        </div>
        <Reveal delay={0.1} className="min-w-0">
          <div
            aria-hidden
            className="flex items-center justify-center gap-3 rounded-3xl border border-white/10 bg-white/[0.02] px-4 py-10 sm:gap-6 sm:p-14"
          >
            <div className="flex size-16 shrink-0 items-center justify-center rounded-2xl border border-white/10 bg-white/[0.03] sm:size-20">
              <BrandLogo
                slug="whatsapp"
                tone="dark"
                decorative
                className="size-10"
              />
            </div>
            <Connector />
            <div className="flex size-16 shrink-0 items-center justify-center rounded-2xl border border-white/10 bg-white/[0.03] sm:size-20">
              <BrandLogo
                slug="messora"
                tone="dark"
                decorative
                className="size-11"
              />
            </div>
            <Connector />
            <div className="flex size-16 shrink-0 items-center justify-center rounded-2xl border border-white/10 bg-white/[0.03] sm:size-20">
              <AppMark tone="dark" className="size-11" />
            </div>
          </div>
        </Reveal>
      </div>
    </section>
  );
}

function Connector() {
  return (
    <span className="relative h-px w-5 shrink-0 bg-gradient-to-r from-white/10 via-[#7DFF86]/70 to-white/10 sm:w-12" />
  );
}
