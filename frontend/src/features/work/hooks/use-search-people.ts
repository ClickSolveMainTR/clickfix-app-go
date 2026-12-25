"use client";

import { useCallback } from "react";

import { personName } from "@/features/teams/types";
import { tenantMembersService } from "@/features/tenant-members/services/tenant-members.service";
import { useTenant } from "@/features/tenant/components/tenant-provider";

/** Members of the organization for a combobox; needs `tenant.members.read`. */
export function useSearchPeople() {
  const { slug } = useTenant();
  return useCallback(
    async (q: string) => {
      const page = await tenantMembersService.list(slug, {
        limit: 50,
        offset: 0,
        sort: "name",
        q: q || undefined,
      });
      return page.items.map((m) => ({
        value: m.user.uuid,
        label: personName(m.user),
        description: m.user.email,
      }));
    },
    [slug],
  );
}
