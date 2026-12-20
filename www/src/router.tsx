import { lazy, type ComponentType } from "react"
import { useStore } from "@nanostores/react"
import { Navigate, Outlet, Route, Routes, useLocation } from "react-router"
import { $session } from "@/lib/api/session"
import { getReturnPath } from "@/lib/return-path"
import { AppLayout } from "@/components/app-layout"
import { LoginPage } from "@/app/login"
import { RegisterPage } from "@/app/register"
import { NotFoundPage } from "@/app/not-found"

// 按需加载页面模块，取其中名为 name 的导出
function lazyPage<K extends string>(
  load: () => Promise<Record<K, ComponentType>>,
  name: K
) {
  return lazy(() => load().then((module) => ({ default: module[name] })))
}

const OverviewPage = lazyPage(() => import("@/app/index"), "OverviewPage")
const ServicesPage = lazyPage(
  () => import("@/app/service-list"),
  "ServicesPage"
)
const ServiceDetailPage = lazyPage(
  () => import("@/app/service-detail"),
  "ServiceDetailPage"
)
const ServiceCreatePage = lazyPage(
  () => import("@/app/service-create"),
  "ServiceCreatePage"
)
const FRPServersPage = lazyPage(
  () => import("@/app/frp-server-list"),
  "FRPServersPage"
)
const FRPServerCreatePage = lazyPage(
  () => import("@/app/frp-server-create"),
  "FRPServerCreatePage"
)
const FRPServerDetailPage = lazyPage(
  () => import("@/app/frp-server-detail"),
  "FRPServerDetailPage"
)
const FRPClientsPage = lazyPage(
  () => import("@/app/frp-client-list"),
  "FRPClientsPage"
)
const FRPClientCreatePage = lazyPage(
  () => import("@/app/frp-client-create"),
  "FRPClientCreatePage"
)
const FRPClientDetailPage = lazyPage(
  () => import("@/app/frp-client-detail"),
  "FRPClientDetailPage"
)
const WorkersPage = lazyPage(() => import("@/app/worker-list"), "WorkersPage")
const WorkerPublishPage = lazyPage(
  () => import("@/app/worker-publish"),
  "WorkerPublishPage"
)
const WorkerCreatePage = lazyPage(
  () => import("@/app/worker-create"),
  "WorkerCreatePage"
)
const WorkerDetailPage = lazyPage(
  () => import("@/app/worker-detail"),
  "WorkerDetailPage"
)
const NetworkList = lazyPage(
  () => import("@/app/wg-network-list"),
  "NetworkList"
)
const NetworkCreate = lazyPage(
  () => import("@/app/wg-network-create"),
  "NetworkCreate"
)
const NetworkDetail = lazyPage(
  () => import("@/app/wg-network-detail"),
  "NetworkDetail"
)
const InterfaceCreate = lazyPage(
  () => import("@/app/wg-interface-create"),
  "InterfaceCreate"
)
const InterfaceDetail = lazyPage(
  () => import("@/app/wg-interface-detail"),
  "InterfaceDetail"
)
const DebugPage = lazyPage(() => import("@/app/debug"), "DebugPage")
const AgentsPage = lazyPage(() => import("@/app/agents"), "AgentsPage")
const AgentDetailPage = lazyPage(
  () => import("@/app/agent-detail"),
  "AgentDetailPage"
)
const AppearancePage = lazyPage(
  () => import("@/app/settings/appearance"),
  "AppearancePage"
)
const AccountPage = lazyPage(
  () => import("@/app/settings/account"),
  "AccountPage"
)
const APITokensPage = lazyPage(
  () => import("@/app/settings/api-tokens"),
  "APITokensPage"
)
const ConnectionPage = lazyPage(
  () => import("@/app/settings/connection"),
  "ConnectionPage"
)
const SettingsLayout = lazyPage(
  () => import("@/components/platform/settings-layout"),
  "SettingsLayout"
)
const SystemPage = lazyPage(() => import("@/app/settings/system"), "SystemPage")

function RequireUser({ signedIn }: { signedIn: boolean }) {
  const location = useLocation()
  if (signedIn) return <Outlet />
  const returnTo = location.pathname + location.search + location.hash
  return (
    <Navigate to={`/login?returnTo=${encodeURIComponent(returnTo)}`} replace />
  )
}

export function AppRouter() {
  const { user } = useStore($session)
  const { search } = useLocation()
  const returnTo = getReturnPath(new URLSearchParams(search).get("returnTo"))
  return (
    <Routes>
      <Route
        path="/login"
        element={user ? <Navigate to={returnTo} replace /> : <LoginPage />}
      />
      <Route
        path="/register"
        element={user ? <Navigate to={returnTo} replace /> : <RegisterPage />}
      />
      <Route element={<RequireUser signedIn={!!user} />}>
        <Route element={<AppLayout />}>
          <Route path="/" element={<OverviewPage />} />
          <Route path="/services" element={<ServicesPage />} />
          <Route path="/services/detail" element={<ServiceDetailPage />} />
          <Route path="/services/create" element={<ServiceCreatePage />} />
          <Route path="/frp/servers/create" element={<FRPServerCreatePage />} />
          <Route path="/frp/servers/detail" element={<FRPServerDetailPage />} />
          <Route path="/frp/servers" element={<FRPServersPage />} />
          <Route path="/frp/clients" element={<FRPClientsPage />} />
          <Route path="/frp/clients/create" element={<FRPClientCreatePage />} />
          <Route path="/frp/clients/detail" element={<FRPClientDetailPage />} />
          <Route path="/workers/publish" element={<WorkerPublishPage />} />
          <Route path="/workers/create" element={<WorkerCreatePage />} />
          <Route path="/workers/detail" element={<WorkerDetailPage />} />
          <Route path="/workers" element={<WorkersPage />} />
          <Route path="/wireguard" element={<NetworkList />} />
          <Route
            path="/wireguard/networks/create"
            element={<NetworkCreate />}
          />
          <Route
            path="/wireguard/networks/detail"
            element={<NetworkDetail />}
          />
          <Route
            path="/wireguard/interfaces/create"
            element={<InterfaceCreate />}
          />
          <Route
            path="/wireguard/interfaces/detail"
            element={<InterfaceDetail />}
          />
          <Route path="/debug" element={<DebugPage />} />
          <Route path="/agents" element={<AgentsPage />} />
          <Route path="/agents/detail" element={<AgentDetailPage />} />
          <Route path="/settings" element={<SettingsLayout />}>
            <Route
              index
              element={<Navigate to="/settings/account" replace />}
            />
            <Route path="account" element={<AccountPage />} />
            <Route path="api-tokens" element={<APITokensPage />} />
            <Route path="appearance" element={<AppearancePage />} />
            <Route path="connection" element={<ConnectionPage />} />
            <Route
              path="system"
              element={
                user?.role === "admin" ? (
                  <SystemPage />
                ) : (
                  <Navigate to="/settings/account" replace />
                )
              }
            />
          </Route>
        </Route>
      </Route>
      <Route
        element={
          user ? (
            <AppLayout />
          ) : (
            <main className="min-h-svh p-4">
              <Outlet />
            </main>
          )
        }
      >
        <Route path="*" element={<NotFoundPage />} />
      </Route>
    </Routes>
  )
}
