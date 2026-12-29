"use client";

import type { ReactNode } from "react";

import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from "@/components/ui/field";

type FormFieldShellProps = {
  name: string;
  label?: ReactNode;
  /** Trailing control next to the label (e.g. forgot-password link). */
  labelAction?: ReactNode;
  description?: string;
  error?: string;
  children: ReactNode;
  orientation?: "vertical" | "horizontal" | "responsive";
  className?: string;
};

/** Ids that tie a field's hint and error to its control. */
export function fieldMessageIds(name: string) {
  return {
    description: `${name}-description`,
    error: `${name}-error`,
  };
}

/**
 * `aria-describedby` for an App* control: the error while there is one,
 * otherwise the hint, so screen readers read what the user sees.
 */
export function fieldDescribedBy(
  name: string,
  { description, error }: { description?: string; error?: string },
): string | undefined {
  const ids = fieldMessageIds(name);
  if (error) return ids.error;
  if (description) return ids.description;
  return undefined;
}

/** Shared label / description / error chrome for App* fields */
export function FormFieldShell({
  name,
  label,
  labelAction,
  description,
  error,
  children,
  orientation = "vertical",
  className,
}: FormFieldShellProps) {
  const ids = fieldMessageIds(name);
  return (
    <Field
      data-invalid={Boolean(error) || undefined}
      orientation={orientation}
      className={className}
    >
      {label ? (
        labelAction ? (
          <div className="flex w-full items-center">
            <FieldLabel htmlFor={name}>{label}</FieldLabel>
            {labelAction}
          </div>
        ) : (
          <FieldLabel htmlFor={name}>{label}</FieldLabel>
        )
      ) : null}
      {children}
      {description && !error ? (
        <FieldDescription id={ids.description}>{description}</FieldDescription>
      ) : null}
      {error ? <FieldError id={ids.error}>{error}</FieldError> : null}
    </Field>
  );
}
