"use client";

import { createContext, useContext, useEffect } from "react";

import { useUnsavedChangesGuard } from "@/hooks/use-unsaved-changes-guard";

/** Lets the AI settings page know whether the open tab has unsaved edits. */
export const UnsavedTabContext = createContext<(dirty: boolean) => void>(
  () => {},
);

/**
 * Report a tab's unsaved edits: the page then asks before switching tabs,
 * and the browser asks before a reload or tab close.
 */
export function useReportUnsavedTab(dirty: boolean) {
  const report = useContext(UnsavedTabContext);
  useEffect(() => {
    report(dirty);
    return () => report(false);
  }, [dirty, report]);
  useUnsavedChangesGuard(dirty);
}

/** Render-anywhere form of `useReportUnsavedTab` (after early returns). */
export function ReportUnsavedTab({ dirty }: { dirty: boolean }) {
  useReportUnsavedTab(dirty);
  return null;
}
