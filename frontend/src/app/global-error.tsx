"use client";

import * as Sentry from "@sentry/nextjs";
import { useEffect } from "react";

/** Root error boundary (replaces the root layout when it throws). */
export default function GlobalError({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  useEffect(() => {
    Sentry.captureException(error);
  }, [error]);

  return (
    <html lang="tr">
      <body
        style={{
          fontFamily: "system-ui, sans-serif",
          display: "grid",
          placeItems: "center",
          minHeight: "100vh",
          margin: 0,
        }}
      >
        <div style={{ textAlign: "center" }}>
          <h1 style={{ fontSize: 20 }}>
            Bir şeyler ters gitti / Something went wrong
          </h1>
          <p style={{ color: "#555", fontSize: 14, maxWidth: 420 }}>
            Sayfayı yeniden denemek sorunu çoğu zaman çözer. / Retrying usually
            fixes this.
          </p>
          <div
            style={{
              marginTop: 16,
              display: "flex",
              gap: 8,
              justifyContent: "center",
            }}
          >
            <button type="button" onClick={reset}>
              Tekrar dene / Try again
            </button>
            {/* eslint-disable-next-line @next/next/no-html-link-for-pages -- the root layout is gone here; a full reload is intended */}
            <a href="/">Ana sayfa / Home</a>
          </div>
        </div>
      </body>
    </html>
  );
}
