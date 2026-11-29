import {
  Fragment,
  Suspense,
  useEffect,
  useState,
  type CSSProperties,
} from "react"
import { Link, Outlet, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbSeparator,
  BreadcrumbList,
  BreadcrumbPage,
} from "@/components/ui/breadcrumb"
import { LanguageSwitcher } from "@/components/language-switcher"
import {
  SidebarInset,
  SidebarProvider,
  SidebarTrigger,
} from "@/components/ui/sidebar"
import { Skeleton } from "@/components/ui/skeleton"
import { TooltipProvider } from "@/components/ui/tooltip"
import { AppSidebar } from "./app-sidebar"
import type { PageNavigation } from "./base/page-layout"
import { updateOverflowTitle } from "@/lib/utils"

export function AppLayout() {
  const { t } = useTranslation()
  const location = useLocation()
  const [navigation, setNavigation] = useState<PageNavigation | null>(null)
  const page = navigation?.locationKey === location.key ? navigation : undefined
  const title = page?.title ?? t("common.loading")
  const parent = page?.parent
  const parents = page?.parents ?? (parent ? [parent] : [])
  useEffect(() => {
    document.title = title + " · FRP Panel"
  }, [title])
  return (
    <TooltipProvider>
      <SidebarProvider style={{ "--sidebar-width": "14rem" } as CSSProperties}>
        <AppSidebar />
        <SidebarInset className="min-w-0">
          <header className="sticky top-0 z-10 flex h-10 shrink-0 items-center gap-2 border-b bg-background px-4">
            <SidebarTrigger
              aria-label={t("navigation.toggleSidebar")}
              className="shrink-0 max-md:size-8"
            />
            <Breadcrumb
              aria-label={t("navigation.position")}
              className="min-w-0 flex-1"
            >
              <BreadcrumbList className="min-w-0 flex-nowrap text-ui">
                {parents.map((ancestor, index) => (
                  <Fragment key={`${ancestor.label}:${index}`}>
                    <BreadcrumbItem
                      className={
                        index > 0 ? "hidden min-w-0 md:inline-flex" : "shrink-0"
                      }
                    >
                      {ancestor.to ? (
                        <BreadcrumbLink
                          className="max-w-48 truncate text-link color-muted"
                          onMouseEnter={updateOverflowTitle}
                          onFocus={updateOverflowTitle}
                          render={<Link to={ancestor.to} />}
                        >
                          {ancestor.label}
                        </BreadcrumbLink>
                      ) : (
                        <span className="color-muted">{ancestor.label}</span>
                      )}
                    </BreadcrumbItem>
                    <BreadcrumbSeparator
                      className={
                        index > 0
                          ? "hidden shrink-0 color-muted md:block"
                          : "shrink-0 color-muted"
                      }
                    />
                  </Fragment>
                ))}
                <BreadcrumbItem className="min-w-0">
                  <BreadcrumbPage
                    className="truncate"
                    onMouseEnter={updateOverflowTitle}
                    onFocus={updateOverflowTitle}
                  >
                    {title}
                  </BreadcrumbPage>
                </BreadcrumbItem>
              </BreadcrumbList>
            </Breadcrumb>
            <div className="ml-auto flex shrink-0 items-center gap-2">
              <LanguageSwitcher />
            </div>
          </header>
          <div className="flex min-w-0 flex-1 flex-col gap-4 p-4">
            {/* 页面模块还在加载：先占位；页面没登记标题时，页头显示「加载中」。
                路由跳转包在 transition 里，已挂载的 Suspense 会一直显示旧页面；按路径换 key，
                每个页面一个新的边界，新边界直接显示占位。只看 pathname，页签和查询参数变化不重挂页面。 */}
            <Suspense
              key={
                location.pathname === "/settings" ||
                location.pathname.startsWith("/settings/")
                  ? "/settings"
                  : location.pathname
              }
              fallback={<Skeleton className="h-64 w-full" />}
            >
              <Outlet context={setNavigation} />
            </Suspense>
          </div>
        </SidebarInset>
      </SidebarProvider>
    </TooltipProvider>
  )
}
