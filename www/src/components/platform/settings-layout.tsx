import { Suspense } from "react"
import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import { Outlet, useMatch, useNavigate } from "react-router"
import { PageLayout } from "@/components/base/page-layout"
import { ScrollableTabsList } from "@/components/base/scrollable-tabs-list"
import { Tabs, TabsContent, TabsTrigger } from "@/components/ui/tabs"
import { Skeleton } from "@/components/ui/skeleton"
import { $session } from "@/lib/api/session"

const settingsTabs = [
  { path: "account", label: "settings.account" },
  { path: "api-tokens", label: "apiTokens.title" },
  { path: "appearance", label: "settings.appearance" },
  { path: "connection", label: "settings.connection" },
  { path: "system", label: "settings.system" },
] as const

export function SettingsLayout() {
  const { t } = useTranslation()
  const { user } = useStore($session)
  const tab = useMatch("/settings/:tab")?.params.tab?.toLowerCase()
  const navigate = useNavigate()
  const tabs = settingsTabs.filter(
    ({ path }) => path !== "system" || user?.role === "admin"
  )
  const active = tabs.find(({ path }) => path === tab)?.path ?? "account"

  return (
    <PageLayout title={t("navigation.settings")}>
      <Tabs
        value={active}
        className="min-w-0 gap-4"
        onValueChange={(path) => navigate(`/settings/${path}`)}
      >
        <ScrollableTabsList aria-label={t("navigation.settings")}>
          {tabs.map(({ path, label }) => (
            <TabsTrigger key={path} value={path}>
              {t(label)}
            </TabsTrigger>
          ))}
        </ScrollableTabsList>
        <TabsContent value={active} className="flex min-w-0 flex-col gap-4">
          <Suspense
            key={active}
            fallback={<Skeleton className="h-64 w-full" />}
          >
            <Outlet />
          </Suspense>
        </TabsContent>
      </Tabs>
    </PageLayout>
  )
}
