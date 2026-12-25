import { realtimeConfig } from "@/config/realtime";

/**
 * Channel name builders — never hardcode channel strings in features.
 */
export const RealtimeChannels = {
  systemNotifications: () => realtimeConfig.channels.systemNotifications,
  tenant: (tenantUuid: string) => realtimeConfig.channels.tenant(tenantUuid),
  user: (userId: number | string) => realtimeConfig.channels.user(userId),
  workspace: (workspaceUuid: string) =>
    realtimeConfig.channels.workspace(workspaceUuid),
  conversation: (conversationUuid: string) =>
    realtimeConfig.channels.conversation(conversationUuid),
  org: (orgUuid: string) => realtimeConfig.channels.org(orgUuid),
  inbox: (orgUuid: string) => realtimeConfig.channels.inbox(orgUuid),
  inboxUser: (orgUuid: string, userUuid: string) =>
    realtimeConfig.channels.inboxUser(orgUuid, userUuid),
  workProject: (orgUuid: string, projectUuid: string) =>
    realtimeConfig.channels.workProject(orgUuid, projectUuid),
  workTask: (orgUuid: string, taskUuid: string) =>
    realtimeConfig.channels.workTask(orgUuid, taskUuid),
  workChannel: (orgUuid: string, channelUuid: string) =>
    realtimeConfig.channels.workChannel(orgUuid, channelUuid),
  /** @deprecated Prefer `tenant` — kept for transitional imports */
  dealer: (dealerId: number | string) =>
    realtimeConfig.channels.tenant(String(dealerId)),
} as const;

export type RealtimeChannelBuilder = typeof RealtimeChannels;

export function isAuthorizedChannelShape(channel: string): boolean {
  if (channel === realtimeConfig.channels.systemNotifications) return true;
  if (/^tenant:[0-9a-fA-F-]+$/.test(channel)) return true;
  if (/^user:[0-9a-fA-F-]+$/.test(channel)) return true;
  if (/^user:\d+$/.test(channel)) return true;
  if (/^workspace:[0-9a-fA-F-]+$/.test(channel)) return true;
  if (/^conversation:[0-9a-fA-F-]+$/.test(channel)) return true;
  if (/^org:[0-9a-fA-F-]+$/.test(channel)) return true;
  if (/^inbox:[0-9a-fA-F-]+$/.test(channel)) return true;
  if (/^inbox:[0-9a-fA-F-]+:[0-9a-fA-F-]+$/.test(channel)) return true;
  if (/^work:[0-9a-fA-F-]+:project:[0-9a-fA-F-]+$/.test(channel)) return true;
  if (/^work:[0-9a-fA-F-]+:task:[0-9a-fA-F-]+$/.test(channel)) return true;
  if (/^work:[0-9a-fA-F-]+:channel:[0-9a-fA-F-]+$/.test(channel)) return true;
  return false;
}
