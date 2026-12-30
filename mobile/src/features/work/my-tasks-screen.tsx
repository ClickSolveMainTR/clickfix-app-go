import { router, Stack } from 'expo-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import { appLocale } from '@/core/format';
import { Chips } from '@/ui/chips';
import { ListRow } from '@/ui/list';
import { PagedList } from '@/ui/paged-list';
import { Select } from '@/ui/select';
import { StatusPill } from '@/ui/status-pill';
import { Text } from '@/ui/text';

import { type MyTask, useMyTasks, useWorkProjects } from './api';
import { CATEGORY_FILTERS, type CategoryFilter, categoryTone, formatDay, isOverdue } from './core';

const ALL = 'all';

/**
 * My tasks (CF-289): open tasks assigned to me across the projects I see,
 * the nearest due date first; filter by status category and project, pull to
 * refresh. Everything else of work management stays on the panel.
 */
export function MyTasksScreen() {
  const { t } = useTranslation('work');
  const [category, setCategory] = useState<CategoryFilter>('open');
  const [project, setProject] = useState<string>(ALL);
  const list = useMyTasks(category, project === ALL ? null : project);
  const projects = useWorkProjects();
  return (
    <>
      <Stack.Screen options={{ title: t('tasks.title') }} />
      <PagedList<MyTask>
        query={list}
        keyOf={(i) => i.uuid}
        emptyIcon="checklist"
        empty={t('tasks.empty_title')}
        emptyBody={t('tasks.empty_body')}
        header={
          <View className="gap-3">
            <Chips<CategoryFilter>
              value={category}
              onChange={setCategory}
              options={CATEGORY_FILTERS.map((c) => ({
                value: c,
                label: c === 'open' ? t('tasks.filter_open') : t(`tasks.category_${c}`),
              }))}
            />
            {projects.data?.items.length ? (
              <Select<string>
                label={t('tasks.project')}
                value={project}
                onChange={setProject}
                searchable={projects.data.items.length > 8}
                options={[
                  { value: ALL, label: t('tasks.all_projects') },
                  ...projects.data.items.map((p) => ({ value: p.uuid, label: `${p.key} · ${p.name}` })),
                ]}
              />
            ) : null}
          </View>
        }
        renderItem={(task, _idx, last) => <TaskRow task={task} last={last} />}
      />
    </>
  );
}

function TaskRow({ task, last }: { task: MyTask; last: boolean }) {
  const { t } = useTranslation('work');
  const overdue = isOverdue(task.due_date, task.status.category);
  const due = task.due_date ? formatDay(task.due_date, appLocale()) : null;
  return (
    <ListRow
      title={task.title}
      titleLines={2}
      subtitle={
        <View className="gap-1.5 pt-1">
          <Text variant="caption" tone="muted" numberOfLines={1}>
            {`${task.code} · ${task.project.name}`}
          </Text>
          <View className="flex-row flex-wrap items-center gap-2">
            <StatusPill label={task.status.name} tone={categoryTone(task.status.category)} />
            <StatusPill label={task.priority.name} tone="neutral" />
          </View>
        </View>
      }
      trailing={
        <Text variant="caption" tone={overdue ? 'danger' : 'muted'}>
          {due ? (overdue ? t('tasks.overdue', { date: due }) : t('tasks.due', { date: due })) : t('tasks.no_due')}
        </Text>
      }
      onPress={() => router.push(`/task/${task.uuid}`)}
      last={last}
    />
  );
}
