import { router, Stack } from 'expo-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import { useDebounced } from '@/core/use-debounced';
import { Chips } from '@/ui/chips';
import { ListRow } from '@/ui/list';
import { PagedList } from '@/ui/paged-list';
import { SearchField } from '@/ui/search-field';
import { StatusPill } from '@/ui/status-pill';
import { Text } from '@/ui/text';

import { type WorkProject, useProjectList } from './api';

type Scope = 'active' | 'archived';

/**
 * Projects (TMS-90): the projects the member sees, by name, with search and
 * the archived ones on their own tab, as on the panel's project list
 * (`frontend/src/features/work`). A project opens its task list.
 */
export function ProjectsScreen() {
  const { t } = useTranslation('work');
  const [text, setText] = useState('');
  const q = useDebounced(text.trim(), 300);
  const [scope, setScope] = useState<Scope>('active');
  const list = useProjectList(q, scope === 'archived');
  return (
    <>
      <Stack.Screen options={{ title: t('projects.title') }} />
      <PagedList<WorkProject>
        query={list}
        keyOf={(p) => p.uuid}
        emptyIcon="package"
        empty={q ? t('projects.no_match') : t('projects.empty_title')}
        emptyBody={q ? undefined : t('projects.empty_body')}
        header={
          <View className="gap-3">
            <SearchField value={text} onChangeText={setText} placeholder={t('projects.search')} />
            <Chips<Scope>
              value={scope}
              onChange={setScope}
              options={[
                { value: 'active', label: t('projects.active') },
                { value: 'archived', label: t('projects.archived') },
              ]}
            />
          </View>
        }
        renderItem={(project, _i, last) => <ProjectRow project={project} last={last} />}
      />
    </>
  );
}

function ProjectRow({ project, last }: { project: WorkProject; last: boolean }) {
  const { t } = useTranslation('work');
  return (
    <ListRow
      title={project.name}
      subtitle={
        <View className="gap-1.5 pt-1">
          <Text variant="caption" tone="muted" numberOfLines={1}>
            {`${project.key} · ${project.owner_department.name}`}
          </Text>
          {project.description ? (
            <Text variant="caption" tone="muted" numberOfLines={2}>
              {project.description}
            </Text>
          ) : null}
          {project.archived_at || project.privacy === 'private' ? (
            <View className="flex-row flex-wrap gap-2">
              {project.archived_at ? <StatusPill label={t('projects.archived_one')} tone="neutral" /> : null}
              {project.privacy === 'private' ? <StatusPill label={t('projects.private')} tone="neutral" /> : null}
            </View>
          ) : null}
        </View>
      }
      onPress={() => router.push(`/work-project/${project.uuid}`)}
      last={last}
    />
  );
}
