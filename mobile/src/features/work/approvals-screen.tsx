import { Stack } from 'expo-router';
import * as WebBrowser from 'expo-web-browser';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { RefreshControl, View } from 'react-native';

import { isApiError } from '@/core/api/errors';
import { WEB_URL } from '@/core/config';
import { formatDateTime } from '@/core/date-format';
import { appLocale } from '@/core/format';
import { errorMessage } from '@/core/i18n';
import { Button } from '@/ui/button';
import { Card } from '@/ui/card';
import { EmptyState } from '@/ui/empty-state';
import { FormSheet } from '@/ui/form-sheet';
import { Input } from '@/ui/input';
import { QueryState } from '@/ui/query-state';
import { Screen } from '@/ui/screen';
import { StatusPill } from '@/ui/status-pill';
import { Text } from '@/ui/text';
import { toast } from '@/ui/toast';

import { useWorkAvailable } from './api';
import { personName } from './core';
import {
  useAccessRequestsToDecide,
  useDecideAccessRequest,
  useDecideMCPApproval,
  usePendingMCPApprovals,
  useStepUpPassword,
  useStepUpStatus,
  type WorkAccessRequest,
  type WorkMCPApproval,
} from './manager-api';
import { argumentLines, canStepUpHere, isDecidable } from './manager-core';

type Rejecting = { kind: 'access' | 'mcp'; uuid: string; title: string };

const failed = (e: unknown) => toast.error(errorMessage(isApiError(e) ? e.code : undefined));
const when = (iso: string) => formatDateTime(appLocale(), { dateStyle: 'medium', timeStyle: 'short' }, iso);

/**
 * What waits for the member's decision in work management (CF-297): the
 * panel's `/work/approvals` (`work-approvals-page.tsx`), "to decide" tab.
 * Requests for access to a project are approved as asked or rejected with a
 * reason; the member's own MCP requests (a sensitive tool, or a private
 * project, TMS-66/TMS-70) are approved after a step-up by password or
 * rejected. Access reviews and chat reviews stay on the panel.
 */
export function WorkApprovalsScreen() {
  const { t } = useTranslation('work');
  const available = useWorkAvailable();
  const access = useAccessRequestsToDecide(available);
  const mcp = usePendingMCPApprovals(available);
  const decideAccess = useDecideAccessRequest();
  const decideMCP = useDecideMCPApproval();
  const [rejecting, setRejecting] = useState<Rejecting | null>(null);
  const [reason, setReason] = useState('');
  const [stepUpFor, setStepUpFor] = useState<string | null>(null);

  if (!available)
    return (
      <>
        <Stack.Screen options={{ title: t('manager.approvals_title') }} />
        <Screen>
          <EmptyState icon="confirm" title={t('manager.unavailable')} />
        </Screen>
      </>
    );

  const refreshing = access.isRefetching || mcp.isRefetching;
  const refresh = () => void Promise.all([access.refetch(), mcp.refetch()]);

  const approveAccess = (r: WorkAccessRequest) =>
    decideAccess.mutate(
      { uuid: r.uuid, approve: true },
      { onSuccess: () => toast.success(t('manager.approved')), onError: failed },
    );

  const approveMCP = (uuid: string) =>
    decideMCP.mutate(
      { uuid, approve: true },
      {
        onSuccess: () => toast.success(t('manager.approved')),
        onError: (e) => (isApiError(e) && e.code === 'STEP_UP_REQUIRED' ? setStepUpFor(uuid) : failed(e)),
      },
    );

  const reject = () => {
    if (!rejecting) return;
    const done = {
      onSuccess: () => {
        toast.success(t('manager.rejected'));
        setRejecting(null);
        setReason('');
      },
      onError: failed,
    };
    if (rejecting.kind === 'access')
      decideAccess.mutate({ uuid: rejecting.uuid, approve: false, reason: reason.trim() }, done);
    else decideMCP.mutate({ uuid: rejecting.uuid, approve: false, reason: reason.trim() || undefined }, done);
  };

  const busy = decideAccess.isPending || decideMCP.isPending;
  return (
    <>
      <Stack.Screen options={{ title: t('manager.approvals_title') }} />
      <FormSheet
        visible={!!rejecting}
        title={t('manager.reject_title')}
        onCancel={() => {
          setRejecting(null);
          setReason('');
        }}
        dirty={!!reason.trim()}
        primary={{
          label: t('manager.reject'),
          onPress: reject,
          loading: busy,
          disabled: busy || (rejecting?.kind === 'access' && !reason.trim()),
        }}
        sections={[
          {
            footer: rejecting?.kind === 'access' ? t('manager.reason_shown') : t('manager.reason_optional'),
            fields: [
              { key: 'what', kind: 'info', label: t('manager.request'), value: rejecting?.title ?? '' },
              {
                key: 'reason',
                kind: 'text',
                label: t('manager.reason'),
                value: reason,
                onChange: setReason,
                multiline: true,
              },
            ],
          },
        ]}
      />
      <StepUpSheet
        approval={stepUpFor}
        onClose={() => setStepUpFor(null)}
        onConfirmed={(uuid) => {
          setStepUpFor(null);
          approveMCP(uuid);
        }}
      />
      <Screen refreshControl={<RefreshControl refreshing={refreshing} onRefresh={refresh} />}>
        <Text variant="footnote" tone="muted">
          {t('manager.approvals_hint')}
        </Text>
        <Card title={t('manager.access_requests')}>
          <QueryState query={access} rows={2}>
            {(data) =>
              data.items.length === 0 ? (
                <Text variant="callout" tone="muted">
                  {t('manager.access_empty')}
                </Text>
              ) : (
                <View className="gap-4">
                  {data.items.map((r) => (
                    <AccessRequestItem
                      key={r.uuid}
                      request={r}
                      busy={busy}
                      onApprove={() => approveAccess(r)}
                      onReject={() =>
                        setRejecting({
                          kind: 'access',
                          uuid: r.uuid,
                          title: `${personName(r.user)} · ${r.project?.name ?? ''}`,
                        })
                      }
                    />
                  ))}
                </View>
              )
            }
          </QueryState>
        </Card>
        <Card title={t('manager.mcp_requests')}>
          <QueryState query={mcp} rows={2}>
            {(data) => {
              const open = data.items.filter((a) => isDecidable(a));
              return open.length === 0 ? (
                <Text variant="callout" tone="muted">
                  {t('manager.mcp_empty')}
                </Text>
              ) : (
                <View className="gap-4">
                  {open.map((a) => (
                    <MCPApprovalItem
                      key={a.uuid}
                      approval={a}
                      busy={busy}
                      onApprove={() => approveMCP(a.uuid)}
                      onReject={() => setRejecting({ kind: 'mcp', uuid: a.uuid, title: a.tool })}
                    />
                  ))}
                </View>
              );
            }}
          </QueryState>
        </Card>
        <Button
          title={t('manager.open_approvals_panel')}
          icon="externalLink"
          variant="ghost"
          onPress={() => void WebBrowser.openBrowserAsync(`${WEB_URL}/work/approvals`)}
        />
      </Screen>
    </>
  );
}

function Actions({ busy, onApprove, onReject }: { busy: boolean; onApprove: () => void; onReject: () => void }) {
  const { t } = useTranslation('work');
  return (
    <View className="flex-row gap-2">
      <Button className="flex-1" title={t('manager.approve')} icon="check" onPress={onApprove} disabled={busy} />
      <Button className="flex-1" title={t('manager.reject')} variant="outline" onPress={onReject} disabled={busy} />
    </View>
  );
}

function AccessRequestItem({
  request,
  busy,
  onApprove,
  onReject,
}: {
  request: WorkAccessRequest;
  busy: boolean;
  onApprove: () => void;
  onReject: () => void;
}) {
  const { t } = useTranslation('work');
  return (
    <View className="gap-2">
      <Text variant="body" className="font-sans-semibold">
        {personName(request.user)}
      </Text>
      <Text variant="footnote" tone="muted">
        {request.project ? `${request.project.key} ${request.project.name}` : t('manager.hidden_project')}
      </Text>
      <View className="flex-row flex-wrap gap-2">
        <StatusPill label={t(`manager.role_${request.role}`)} tone="neutral" />
        <StatusPill label={t('manager.duration', { count: request.duration_days })} tone="neutral" />
      </View>
      {request.reason ? (
        <Text variant="callout" selectable>
          {request.reason}
        </Text>
      ) : null}
      <Text variant="caption" tone="muted">
        {when(request.created_at)}
      </Text>
      <Actions busy={busy} onApprove={onApprove} onReject={onReject} />
    </View>
  );
}

function MCPApprovalItem({
  approval,
  busy,
  onApprove,
  onReject,
}: {
  approval: WorkMCPApproval;
  busy: boolean;
  onApprove: () => void;
  onReject: () => void;
}) {
  const { t } = useTranslation('work');
  const lines = argumentLines(approval.arguments);
  return (
    <View className="gap-2">
      <View className="flex-row flex-wrap items-center gap-2">
        <StatusPill
          label={approval.kind === 'private_project' ? t('manager.kind_private') : t('manager.kind_tool')}
          tone="problem"
        />
        <Text variant="body" className="font-sans-semibold">
          {approval.tool}
        </Text>
      </View>
      {approval.project ? (
        <Text variant="footnote" tone="muted">
          {`${approval.project.key} ${approval.project.name}`}
        </Text>
      ) : null}
      {approval.client_name ? (
        <Text variant="footnote" tone="muted">
          {t('manager.client', { name: approval.client_name })}
        </Text>
      ) : null}
      {lines.length ? (
        <View className="gap-0.5 rounded-md bg-muted p-2">
          {lines.map((line) => (
            <Text key={line} variant="caption" className="font-mono" numberOfLines={2}>
              {line}
            </Text>
          ))}
        </View>
      ) : null}
      <Text variant="caption" tone="muted">
        {t('manager.decide_until', { time: when(approval.expires_at) })}
      </Text>
      <Actions busy={busy} onApprove={onApprove} onReject={onReject} />
    </View>
  );
}

/**
 * The step-up an MCP approval needs: the member's password here; a member
 * who has no password (passkey or authenticator only) approves on the panel.
 */
function StepUpSheet({
  approval,
  onClose,
  onConfirmed,
}: {
  approval: string | null;
  onClose: () => void;
  onConfirmed: (uuid: string) => void;
}) {
  const { t } = useTranslation('work');
  const status = useStepUpStatus(!!approval);
  const confirm = useStepUpPassword();
  const [password, setPassword] = useState('');
  const methods = status.data?.methods;
  const here = canStepUpHere(methods);
  const close = () => {
    setPassword('');
    onClose();
  };
  return (
    <FormSheet
      visible={!!approval}
      title={t('manager.step_up_title')}
      onCancel={close}
      primary={
        here
          ? {
              label: t('manager.step_up_confirm'),
              loading: confirm.isPending,
              disabled: !password || confirm.isPending,
              onPress: () =>
                confirm.mutate(password, {
                  onSuccess: () => {
                    setPassword('');
                    if (approval) onConfirmed(approval);
                  },
                  onError: failed,
                }),
            }
          : undefined
      }>
      <View className="gap-3 p-4">
        {status.isPending ? (
          <Text variant="callout" tone="muted">
            {t('manager.step_up_loading')}
          </Text>
        ) : here ? (
          <>
            <Text variant="callout" tone="muted">
              {t('manager.step_up_body')}
            </Text>
            <Input
              label={t('manager.password')}
              value={password}
              onChangeText={setPassword}
              secureTextEntry
              autoCapitalize="none"
              autoComplete="current-password"
              textContentType="password"
            />
          </>
        ) : (
          <>
            <Text variant="callout" tone="muted">
              {t('manager.step_up_panel')}
            </Text>
            <Button
              title={t('manager.open_approvals_panel')}
              icon="externalLink"
              variant="outline"
              onPress={() => {
                close();
                void WebBrowser.openBrowserAsync(`${WEB_URL}/work/approvals`);
              }}
            />
          </>
        )}
      </View>
    </FormSheet>
  );
}
