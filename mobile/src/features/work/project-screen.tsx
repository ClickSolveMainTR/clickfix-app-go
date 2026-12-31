import { router, Stack, useLocalSearchParams } from 'expo-router';
import * as WebBrowser from 'expo-web-browser';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import { isApiError } from '@/core/api/errors';
import { WEB_URL } from '@/core/config';
import { appLocale } from '@/core/format';
import { useDebounced } from '@/core/use-debounced';
import { Button } from '@/ui/button';
import { Chips } from '@/ui/chips';
import { EmptyState } from '@/ui/empty-state';
import { ListRow } from '@/ui/list';
import { PagedList } from '@/ui/paged-list';
import { Screen } from '@/ui/screen';
import { SearchField } from '@/ui/search-field';
import { StatusPill } from '@/ui/status-pill';
import { Text } from '@/ui/text';

import { type ProjectTask, type WorkProjectDetail, useProjectTasks, useWorkProject } from './api';
import { ASSIGNEE_FILTERS, type AssigneeFilter, categoryTone, formatDay, isOverdue, personName } from './core';

/**
 * One project (TMS-90): its name, key and department, and its tasks with
 * search and an assignee filter (everybody, me, nobody). A task opens the
 * task screen with its comments; boards and settings stay on the panel.
 */
export function ProjectScreen() {
  const { t } = useTranslation('work');
  const { uuid = '' } = useLocalSearchParams<{ uuid: string }>();
  const project = useWorkProject(uuid);
  const [text, setText] = useState('');
  const q = useDebounced(text.trim(), 300);
  const [assignee, setAssignee] = useState<AssigneeFilter>('all');
  const tasks = useProjectTasks(uuid, assignee, q);

  // Only a 404 means "not found": a network or server error offers a retry, and
  // a failed refresh keeps what is already on screen.
  const missing = isApiError(project.error) && project.error.status === 404;
  if (project.isError && (missing || !project.data))
    return (
      <>
        <Stack.Screen options={{ title: t('projects.project') }} />
        <Screen>
          {missing ? (
            <EmptyState icon="package" title={t('projects.not_found')} body={t('projects.not_found_body')} />
          ) : (
            <EmptyState
              icon="package"
              title={t('common:load_failed')}
              body={t('common:error_generic')}
              action={{ title: t('common:retry'), icon: 'refresh', onPress: () => void project.refetch() }}
            />
          )}
        </Screen>
      </>
    );

  return (
    <>
      <Stack.Screen options={{ title: project.data?.key ?? t('projects.project') }} />
      <PagedList<ProjectTask>
        query={tasks}
        keyOf={(task) => task.uuid}
        emptyIcon="checklist"
        empty={q || assignee !== 'all' ? t('projects.no_tasks_match') : t('projects.no_tasks')}
        header={
          <View className="gap-3">
            {project.data ? <ProjectHeader project={project.data} /> : null}
            <SearchField value={text} onChangeText={setText} placeholder={t('projects.search_tasks')} />
            <Chips<AssigneeFilter>
              value={assignee}
              onChange={setAssignee}
              options={ASSIGNEE_FILTERS.map((a) => ({ value: a, label: t(`projects.assignee_${a}`) }))}
            />
          </View>
        }
        renderItem={(task, _i, last) => <ProjectTaskRow task={task} last={last} />}
      />
    </>
  );
}

function ProjectHeader({ project }: { project: WorkProjectDetail }) {
  const { t } = useTranslation('work');
  return (
    <View className="gap-2 pb-1">
      <Text variant="footnote" tone="muted">
        {`${project.key} · ${project.owner_department.name}`}
      </Text>
      <Text variant="title" selectable>
        {project.name}
      </Text>
      {project.description ? (
        <Text variant="callout" tone="muted" numberOfLines={4} selectable>
          {project.description}
        </Text>
      ) : null}
      {project.archived_at ? (
        <View className="flex-row">
          <StatusPill label={t('projects.archived_one')} tone="neutral" />
        </View>
      ) : null}
      <Button
        title={t('projects.open_panel')}
        icon="externalLink"
        variant="ghost"
        onPress={() => void WebBrowser.openBrowserAsync(`${WEB_URL}/work/projects/${project.uuid}`)}
      />
    </View>
  );
}

function ProjectTaskRow({ task, last }: { task: ProjectTask; last: boolean }) {
  const { t } = useTranslation('work');
  const overdue = isOverdue(task.due_date, task.status.category);
  const due = task.due_date ? formatDay(task.due_date, appLocale()) : null;
  const who = personName(task.assignee);
  return (
    <ListRow
      title={task.title}
      titleLines={2}
      subtitle={
        <View className="gap-1.5 pt-1">
          <Text variant="caption" tone="muted" numberOfLines={1}>
            {`${task.code} · ${who || t('tasks.unassigned')}`}
          </Text>
          <View className="flex-row flex-wrap items-center gap-2">
            <StatusPill label={task.status.name} tone={categoryTone(task.status.category)} />
            <StatusPill label={task.priority.name} tone="neutral" />
          </View>
        </View>
      }
      trailing={
        due ? (
          <Text variant="caption" tone={overdue ? 'danger' : 'muted'}>
            {overdue ? t('tasks.overdue', { date: due }) : t('tasks.due', { date: due })}
          </Text>
        ) : undefined
      }
      onPress={() => router.push(`/task/${task.uuid}`)}
      last={last}
    />
  );
}
