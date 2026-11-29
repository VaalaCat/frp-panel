import { useTranslation } from "react-i18next"
import { useStore } from "@nanostores/react"
import { Link, NavLink, useLocation, useNavigate } from "react-router"
import {
  ChevronsUpDownIcon,
  LayoutDashboardIcon,
  LogOutIcon,
  SettingsIcon,
} from "lucide-react"
import { BrandLogo } from "@/components/brand-logo"
import { entityIcons } from "@/lib/entity-icons"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarSeparator,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
  useSidebar,
} from "@/components/ui/sidebar"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { logoutOptions } from "@/lib/query/auth"
import { ApiError } from "@/lib/api/request"
import { $session } from "@/lib/api/session"

export function AppSidebar() {
  const { t } = useTranslation()
  const { user } = useStore($session)
  const { isMobile, setOpenMobile } = useSidebar()
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const mutation = useMutation(logoutOptions)
  const pending = mutation.isPending
  async function signOut() {
    if (client.isMutating({ mutationKey: logoutOptions.mutationKey })) return
    let logoutError: object | undefined
    try {
      await mutation.mutateAsync()
    } catch (error) {
      const failure =
        error instanceof Error
          ? error
          : new ApiError("退出失败", {
              kind: "network",
              localMessage: { key: "common.errors.requestFailed" },
            })
      // History 会丢失 Error 的自定义属性，传普通对象保留翻译和诊断信息。
      logoutError = {
        ...failure,
        message: failure.message,
        cause: failure.cause,
      }
    }
    if (!$session.get().user && !$session.get().token)
      navigate("/login", { replace: true, state: { logoutError } })
  }
  return (
    <Sidebar collapsible="icon">
      <SidebarHeader className="h-10 justify-center px-2 py-0">
        <SidebarMenuButton
          render={<Link to="/" />}
          aria-label={t("navigation.home")}
          className="flex min-w-0 items-center gap-2 overflow-hidden"
        >
          <BrandLogo className="size-4" />
          <span className="truncate text-ui group-data-[collapsible=icon]:hidden">
            FRP Panel
          </span>
        </SidebarMenuButton>
      </SidebarHeader>
      <SidebarContent>
        {[
          {
            label: undefined,
            items: [
              {
                path: "/",
                label: t("navigation.overview"),
                icon: LayoutDashboardIcon,
              },
            ],
          },
          {
            label: t("navigation.network"),
            items: [
              {
                path: "/services",
                label: t("service.title"),
                icon: entityIcons.service,
              },
              {
                path: "/frp/servers",
                label: t("ingress.title"),
                icon: entityIcons.gateway,
              },
              {
                path: "/frp/clients",
                label: t("connector.title"),
                icon: entityIcons.connector,
              },
              {
                path: "/wireguard",
                label: t("wg.title"),
                icon: entityIcons.network,
              },
              {
                path: "/agents",
                label: t("agent.title"),
                icon: entityIcons.node,
              },
            ],
          },
          {
            label: t("worker.applicationGroup"),
            items: [
              {
                path: "/workers",
                label: t("worker.title"),
                icon: entityIcons.worker,
              },
            ],
          },
          {
            label: t("debug.operations"),
            items: [
              {
                path: "/debug",
                label: t("debug.title"),
                icon: entityIcons.debug,
              },
            ],
          },
        ].map((group, index) => (
          <SidebarGroup key={index}>
            {index > 0 && <SidebarSeparator className="mx-0" />}
            {group.label && (
              <SidebarGroupLabel>{group.label}</SidebarGroupLabel>
            )}
            <SidebarGroupContent>
              <SidebarMenu>
                {group.items.map(({ path, label, icon: Icon }) => (
                  <SidebarMenuItem key={path}>
                    <SidebarMenuButton
                      isActive={
                        pathname === path ||
                        (path !== "/" && pathname.startsWith(path + "/"))
                      }
                      tooltip={label}
                      render={<NavLink to={path} end />}
                      onClick={() => setOpenMobile(false)}
                    >
                      <Icon />
                      <span>{label}</span>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                ))}
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
        ))}
      </SidebarContent>
      <SidebarFooter>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              isActive={
                pathname === "/settings" || pathname.startsWith("/settings/")
              }
              tooltip={t("navigation.settings")}
              render={<NavLink to="/settings" />}
              onClick={() => setOpenMobile(false)}
            >
              <SettingsIcon />
              <span>{t("navigation.settings")}</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
          <SidebarMenuItem>
            <DropdownMenu>
              <DropdownMenuTrigger
                render={<SidebarMenuButton tooltip={t("navigation.account")} />}
                aria-label={t("navigation.accountMenu")}
                disabled={pending}
              >
                <entityIcons.user />
                <span>{user?.userName || t("navigation.account")}</span>
                <ChevronsUpDownIcon className="ml-auto" />
              </DropdownMenuTrigger>
              <DropdownMenuContent
                side={isMobile ? "top" : "right"}
                align="end"
                className="min-w-48"
              >
                <DropdownMenuGroup>
                  <DropdownMenuLabel>
                    <p className="text-ui">
                      {user?.userName || t("navigation.account")}
                    </p>
                    {user?.email && (
                      <p className="text-ui wrap-anywhere color-muted">
                        {user.email}
                      </p>
                    )}
                  </DropdownMenuLabel>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem
                    render={<Link to="/settings/account" />}
                    onClick={() => setOpenMobile(false)}
                  >
                    <entityIcons.user />
                    {t("accountSettings.title")}
                  </DropdownMenuItem>
                  <DropdownMenuItem onClick={signOut} disabled={pending}>
                    <LogOutIcon />
                    {t("navigation.logout")}
                  </DropdownMenuItem>
                </DropdownMenuGroup>
              </DropdownMenuContent>
            </DropdownMenu>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
      <SidebarRail
        aria-label={t("navigation.toggleSidebar")}
        title={t("navigation.toggleSidebar")}
      />
    </Sidebar>
  )
}
