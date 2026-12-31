"use client";

import { useQuery } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import {
  accessKeys,
  retry,
  useAccessMutation,
} from "@/features/work/hooks/use-access";
import { mcpApprovalsService } from "@/features/work/services/mcp-approvals.service";
import type { WorkMCPApproval } from "@/features/work/types";

export function useMCPApprovals(params: {
  limit: number;
  offset: number;
  status?: WorkMCPApproval["status"];
}) {
  const slug = useActiveOrganization().active?.slug ?? "";
  return useQuery({
    queryKey: [...accessKeys.all(slug), "mcp-approvals", params],
    queryFn: () => mcpApprovalsService.list(slug, params),
    enabled: Boolean(slug),
    // Keep the rows while paging, but never those of another organization.
    placeholderData: (previous, query) =>
      query?.queryKey[1] === slug ? previous : undefined,
    // The MCP client asks while the page is open.
    refetchInterval: 30_000,
    retry,
  });
}

export function useApproveMCPApproval() {
  return useAccessMutation(
    (slug, uuid: string) => mcpApprovalsService.approve(slug, uuid),
    "work.mcp_approvals.toast.approved",
  );
}

export function useRejectMCPApproval() {
  return useAccessMutation(
    (slug, uuid: string) => mcpApprovalsService.reject(slug, uuid),
    "work.approvals.toast.rejected",
  );
}
