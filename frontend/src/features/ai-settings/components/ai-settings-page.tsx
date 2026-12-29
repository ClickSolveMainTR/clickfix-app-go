"use client";

import { SlidersHorizontal } from "lucide-react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useCallback, useRef } from "react";

import { ErrorState } from "@/components/common/error-state";
import { EntityPage } from "@/components/entity/entity-page";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { useActiveOrganization } from "@/features/organizations";
import { useDialogs } from "@/providers/dialog-provider";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

import { AI_SETTINGS_TABS } from "./tab-registry";
import { UnsavedTabContext } from "./unsaved-tab";

/**
 * Organization "Yapay zeka" settings (`/settings/ai?tab=`): one page whose
 * tabs come from `AI_SETTINGS_TABS`. Reading needs `tenant.settings.read`,
 * changes `tenant.settings.write`.
 */
export function AISettingsPage() {
  const { t } = useLocale();
  const { can } = usePermission();
  const { active } = useActiveOrganization();
  const router = useRouter();
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const requested = searchParams.get("tab") ?? "";
  const tabs = AI_SETTINGS_TABS.filter(
    (x) => !x.permission || can(x.permission),
  );
  const current = tabs.find((x) => x.id === requested) ?? tabs[0];
  const tab = current.id;
  const basic = tabs.filter((x) => !x.advanced);
  const advanced = tabs.filter((x) => x.advanced);
  const { confirm } = useDialogs();
  // The open tab reports unsaved edits; switching away asks first.
  const dirtyRef = useRef(false);
  const reportDirty = useCallback((dirty: boolean) => {
    dirtyRef.current = dirty;
  }, []);
  const selectTab = async (value: string) => {
    if (value === tab) return;
    if (dirtyRef.current) {
      const ok = await confirm({
        title: t("ai_settings.unsaved.title"),
        description: t("ai_settings.unsaved.description"),
        confirmLabel: t("ai_settings.unsaved.confirm"),
        variant: "destructive",
      });
      if (!ok) return;
      dirtyRef.current = false;
    }
    const params = new URLSearchParams();
    params.set("tab", value);
    router.replace(`${pathname}?${params.toString()}`, { scroll: false });
  };
  const props = {
    slug: active?.slug ?? "",
    canWrite: can(permissions.tenant.settings.write),
    canRun: can(permissions.tenant.conversations.reply),
    canManage: can(permissions.tenant.aiInsights.manage),
  };

  return (
    <EntityPage
      title={t("ai_settings.title")}
      description={t("ai_settings.description")}
      permission={permissions.tenant.settings.read}
      forbiddenFallback={
        <ErrorState
          title={t("common.error_forbidden")}
          description={t("ai_settings.forbidden")}
        />
      }
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("layout.section_settings") },
        { label: t("ai_settings.title") },
      ]}
    >
      {!props.canWrite && (
        <p className="text-muted-foreground mb-4 text-sm">
          {t("ai_settings.read_only")}
        </p>
      )}
      <Tabs
        value={tab}
        onValueChange={(value) => void selectTab(value)}
        className="gap-4"
      >
        <div className="-mx-1 space-y-2 overflow-x-auto px-1 pb-1">
          <TabsList className="w-max">
            {basic.map(({ id, labelKey, icon: Icon }) => (
              <TabsTrigger key={id} value={id} className="flex-none gap-1.5">
                <Icon className="size-4" />
                {t(labelKey)}
              </TabsTrigger>
            ))}
            {advanced.length > 0 && (
              // Opens the first advanced tab, or stands for the open one.
              <TabsTrigger
                value={current.advanced ? tab : advanced[0].id}
                className="flex-none gap-1.5"
              >
                <SlidersHorizontal className="size-4" />
                {t("ai_settings.tabs.advanced")}
              </TabsTrigger>
            )}
          </TabsList>
          {current.advanced && (
            <nav
              aria-label={t("ai_settings.tabs.advanced")}
              className="flex w-max gap-1"
            >
              {advanced.map(({ id, labelKey, icon: Icon }) => (
                <Button
                  key={id}
                  size="sm"
                  variant={id === tab ? "secondary" : "ghost"}
                  aria-current={id === tab ? "page" : undefined}
                  onClick={() => void selectTab(id)}
                >
                  <Icon className="size-4" />
                  {t(labelKey)}
                </Button>
              ))}
            </nav>
          )}
        </div>
        <UnsavedTabContext.Provider value={reportDirty}>
          {props.slug &&
            tabs.map(({ id, component: Tab }) => (
              <TabsContent key={id} value={id}>
                {tab === id && <Tab key={props.slug} {...props} />}
              </TabsContent>
            ))}
        </UnsavedTabContext.Provider>
      </Tabs>
    </EntityPage>
  );
}
