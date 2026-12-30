import { router, Stack, useLocalSearchParams } from 'expo-router';
import * as WebBrowser from 'expo-web-browser';
import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import { WEB_URL } from '@/core/config';
import { Button } from '@/ui/button';
import { EmptyState } from '@/ui/empty-state';
import { Screen } from '@/ui/screen';

import { useWorkAvailable } from './api';
import { desktopPath } from './core';

/**
 * A work link with no mobile screen (projects, approvals, channels; CF-290):
 * the push still opens the app, says the record is on the desktop panel and
 * links there instead of doing nothing.
 */
export function DesktopScreen() {
  const { t } = useTranslation('work');
  const { path } = useLocalSearchParams<{ path?: string }>();
  const target = desktopPath(path) ?? '/work';
  const available = useWorkAvailable();
  return (
    <>
      <Stack.Screen options={{ title: t('tasks.desktop_title') }} />
      <Screen>
        <EmptyState icon="externalLink" title={t('tasks.desktop_title')} body={t('tasks.desktop_body')} />
        <View className="gap-3 px-4">
          <Button
            title={t('tasks.desktop_open')}
            icon="externalLink"
            onPress={() => void WebBrowser.openBrowserAsync(`${WEB_URL}${target}`)}
          />
          {available ? (
            <Button
              title={t('tasks.desktop_my_tasks')}
              icon="checklist"
              variant="ghost"
              onPress={() => router.replace('/more/my-tasks')}
            />
          ) : null}
        </View>
      </Screen>
    </>
  );
}
