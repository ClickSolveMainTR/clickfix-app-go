import { router, Stack, useLocalSearchParams } from 'expo-router';
import * as WebBrowser from 'expo-web-browser';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ActivityIndicator, Alert, RefreshControl, View } from 'react-native';

import { isApiError } from '@/core/api/errors';
import { API_URL } from '@/core/config';
import { appLocale, formatShort } from '@/core/format';
import { errorMessage } from '@/core/i18n';
import { Button } from '@/ui/button';
import { Card } from '@/ui/card';
import { FormSheet } from '@/ui/form-sheet';
import { Icon } from '@/ui/icon';
import { List, ListRow, SectionHeader } from '@/ui/list';
import { Markdown } from '@/ui/markdown';
import { QueryState } from '@/ui/query-state';
import { FormScreen } from '@/ui/screen';
import { Select } from '@/ui/select';
import { StatusPill } from '@/ui/status-pill';
import { Text } from '@/ui/text';
import { toast } from '@/ui/toast';
import { useManualRefresh } from '@/ui/use-manual-refresh';

import {
  taskAttachmentUrl,
  type WorkActivity,
  type WorkAttachment,
  type WorkComment,
  type WorkTask,
  useAddTaskComment,
  useSetTaskStatus,
  useTaskActivity,
  useTaskAttachments,
  useTaskComments,
  useTaskStatuses,
  useWorkTask,
} from './api';
import { categoryTone, formatDay, isOverdue, personName } from './core';

const fail = (e: unknown) => toast.error(errorMessage(isApiError(e) ? e.code : undefined));

/**
 * One task (CF-289): its fields, status change for who may work on it,
 * comments to read and write, files through short-lived signed links and the
 * activity feed. Editing the rest stays on the panel.
 */
export function TaskScreen() {
  const { t } = useTranslation('work');
  const { uuid } = useLocalSearchParams<{ uuid: string }>();
  const task = useWorkTask(uuid);
  const comments = useTaskComments(uuid);
  const activity = useTaskActivity(uuid);
  const attachments = useTaskAttachments(uuid);
  const refresh = useManualRefresh({
    isRefetching: task.isRefetching,
    refetch: () => Promise.all([task.refetch(), comments.refetch(), activity.refetch(), attachments.refetch()]),
  });
  const add = useAddTaskComment(uuid);
  const [commenting, setCommenting] = useState(false);
  const [comment, setComment] = useState('');

  return (
    <>
      <Stack.Screen options={{ title: task.data?.code ?? t('tasks.task') }} />
      <FormScreen
        refreshControl={<RefreshControl {...refresh} />}
        footer={
          task.data ? (
            <Button title={t('tasks.add_comment')} icon="add" variant="ghost" onPress={() => setCommenting(true)} />
          ) : undefined
        }>
        <QueryState query={task}>
          {(data) => (
            <View className="gap-5">
              <Header task={data} />
              <Fields task={data} />
              <View className="gap-2">
                <SectionHeader title={t('tasks.description')} />
                <Card>
                  {data.description.trim() ? (
                    <Markdown source={data.description} />
                  ) : (
                    <Text variant="footnote" tone="muted">
                      {t('tasks.no_description')}
                    </Text>
                  )}
                </Card>
              </View>
              <Attachments task={data.uuid} items={attachments.data?.items ?? []} />
              <Comments items={comments.data?.items ?? []} loading={comments.isLoading} />
              <Activity items={activity.data?.items ?? []} loading={activity.isLoading} />
            </View>
          )}
        </QueryState>
      </FormScreen>
      <FormSheet
        visible={commenting}
        title={t('tasks.add_comment')}
        onCancel={() => {
          setCommenting(false);
          setComment('');
        }}
        dirty={!!comment}
        primary={{
          label: t('tasks.send_comment'),
          disabled: !comment.trim(),
          loading: add.isPending,
          onPress: () =>
            add.mutate(comment.trim(), {
              onSuccess: () => {
                setComment('');
                setCommenting(false);
              },
              onError: fail,
            }),
        }}
        sections={[
          {
            fields: [
              {
                key: 'comment',
                kind: 'text',
                label: t('tasks.comment'),
                value: comment,
                onChange: setComment,
                multiline: true,
              },
            ],
          },
        ]}
      />
    </>
  );
}

function Header({ task }: { task: WorkTask }) {
  const { t } = useTranslation('work');
  return (
    <View className="gap-2">
      {/* A task dispatched to the member's department hides the rest of its project. */}
      <Text
        variant="footnote"
        tone="muted"
        accessibilityRole={task.via_dispatch ? undefined : 'link'}
        onPress={task.via_dispatch ? undefined : () => router.push(`/work-project/${task.project.uuid}`)}>
        {`${task.code} · ${task.project.name}`}
      </Text>
      <Text variant="title" selectable>
        {task.title}
      </Text>
      <View className="flex-row flex-wrap items-center gap-2">
        <StatusPill label={task.status.name} tone={categoryTone(task.status.category)} />
        <StatusPill label={task.priority.name} />
        {task.labels.map((l) => (
          <StatusPill key={l.uuid} label={l.name} />
        ))}
      </View>
      {task.via_dispatch ? (
        <Text variant="footnote" tone="muted">
          {t('tasks.via_dispatch')}
        </Text>
      ) : null}
    </View>
  );
}

function Fields({ task }: { task: WorkTask }) {
  const { t } = useTranslation('work');
  const statuses = useTaskStatuses(task);
  const update = useSetTaskStatus(task.uuid);
  const due = formatDay(task.due_date, appLocale());
  const setStatus = (status: string, ignoreBlockers = false) =>
    update.mutate(
      { version: task.version, status, ignoreBlockers },
      {
        onError: (e) => {
          // The API names the open tasks this one waits for; going on is the member's call.
          if (isApiError(e, 'WORK_TASK_BLOCKED')) {
            const names = (e.details ?? [])
              .map((d) => d.message)
              .filter(Boolean)
              .join(', ');
            Alert.alert(t('tasks.blocked_title'), t('tasks.blocked_body', { tasks: names }), [
              { text: t('common:cancel'), style: 'cancel' },
              { text: t('tasks.blocked_go'), onPress: () => setStatus(status, true) },
            ]);
            return;
          }
          fail(e);
        },
      },
    );
  return (
    <View className="gap-3">
      {task.can_work && statuses.length ? (
        <Select<string>
          label={t('tasks.change_status')}
          value={task.status.uuid}
          disabled={update.isPending}
          onChange={(s) => {
            if (s !== task.status.uuid) setStatus(s);
          }}
          options={statuses.map((s) => ({ value: s.uuid, label: s.name }))}
        />
      ) : null}
      <List>
        <ListRow icon="statusOpen" title={t('tasks.status')} trailing={<Value text={task.status.name} />} />
        <ListRow icon="priorityFlag" title={t('tasks.priority')} trailing={<Value text={task.priority.name} />} />
        <ListRow
          icon="calendar"
          title={t('tasks.due_date')}
          trailing={<Value text={due || t('tasks.no_due')} danger={isOverdue(task.due_date, task.status.category)} />}
        />
        <ListRow
          icon="user"
          title={t('tasks.assignee')}
          trailing={<Value text={personName(task.assignee) || t('tasks.unassigned')} />}
          last={!task.mentions.length}
        />
        {task.mentions.length ? (
          <ListRow
            icon="mention"
            title={t('tasks.mentions')}
            subtitle={task.mentions.map(personName).join(', ')}
            last
          />
        ) : null}
      </List>
    </View>
  );
}

function Value({ text, danger }: { text: string; danger?: boolean }) {
  return (
    <Text variant="callout" tone={danger ? 'danger' : 'muted'} numberOfLines={1}>
      {text}
    </Text>
  );
}

function Attachments({ task, items }: { task: string; items: WorkAttachment[] }) {
  const { t } = useTranslation('work');
  const [busy, setBusy] = useState<string | null>(null);
  if (!items.length) return null;
  // The link is the API's own and lives a few minutes; it is fetched on each tap.
  const open = async (a: WorkAttachment) => {
    setBusy(a.uuid);
    try {
      const signed = await taskAttachmentUrl(task, a.uuid);
      await WebBrowser.openBrowserAsync(signed.url.startsWith('http') ? signed.url : `${API_URL}${signed.url}`);
    } catch (e) {
      fail(e);
    } finally {
      setBusy(null);
    }
  };
  return (
    <View className="gap-2">
      <SectionHeader title={t('tasks.attachments')} />
      <List>
        {items.map((a, idx) => (
          <ListRow
            key={a.uuid}
            icon="attachment"
            title={a.filename}
            subtitle={a.quarantined ? t('tasks.quarantined') : formatShort(a.created_at)}
            disabled={a.quarantined || busy !== null}
            trailing={
              busy === a.uuid ? (
                <ActivityIndicator />
              ) : a.quarantined ? null : (
                <View accessibilityLabel={t('tasks.open_file')}>
                  <Icon name="externalLink" size={18} tone="muted-foreground" />
                </View>
              )
            }
            onPress={a.quarantined ? undefined : () => void open(a)}
            last={idx === items.length - 1}
          />
        ))}
      </List>
    </View>
  );
}

function Comments({ items, loading }: { items: WorkComment[]; loading: boolean }) {
  const { t } = useTranslation('work');
  return (
    <View className="gap-2">
      <SectionHeader title={t('tasks.comments')} />
      {loading ? (
        <ActivityIndicator />
      ) : items.length ? (
        <View className="gap-3">
          {items.map((c) => (
            <Card key={c.uuid}>
              <View className="gap-2">
                <Text variant="caption" tone="muted">
                  {[
                    personName(c.author) || t('tasks.deleted_user'),
                    formatShort(c.created_at),
                    c.edited_at ? t('tasks.edited') : null,
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </Text>
                <Markdown source={c.body} />
              </View>
            </Card>
          ))}
        </View>
      ) : (
        <Text variant="footnote" tone="muted">
          {t('tasks.no_comments')}
        </Text>
      )}
    </View>
  );
}

const KNOWN_FIELDS = new Set([
  'title',
  'description',
  'status',
  'priority',
  'assignee',
  'labels',
  'start_date',
  'due_date',
  'story_points',
  'parent',
]);

function Activity({ items, loading }: { items: WorkActivity[]; loading: boolean }) {
  const { t } = useTranslation('work');
  const what = (a: WorkActivity) => {
    if (a.action !== 'updated') return t(`tasks.action_${a.action}`);
    if (!a.changed_fields.length) return t('tasks.action_updated_plain');
    const fields = a.changed_fields.map((f) => (KNOWN_FIELDS.has(f) ? t(`tasks.field_${f}`) : f.replace(/_/g, ' ')));
    return t('tasks.action_updated', { fields: fields.join(', ') });
  };
  return (
    <View className="gap-2">
      <SectionHeader title={t('tasks.activity')} />
      {loading ? (
        <ActivityIndicator />
      ) : items.length ? (
        <List>
          {items.map((a, idx) => (
            <ListRow
              key={a.uuid}
              title={`${personName(a.actor) || t('tasks.system')} ${what(a)}`}
              titleLines={3}
              subtitle={[formatShort(a.created_at), a.automated ? t('tasks.automated') : null]
                .filter(Boolean)
                .join(' · ')}
              last={idx === items.length - 1}
            />
          ))}
        </List>
      ) : (
        <Text variant="footnote" tone="muted">
          {t('tasks.no_activity')}
        </Text>
      )}
    </View>
  );
}
