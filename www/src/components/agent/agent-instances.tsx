import { InterfaceList } from "@/components/wireguard/interface-list"
import { Link, useSearchParams, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { PlusIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Tabs, TabsTrigger, TabsContent } from "@/components/ui/tabs"
import { ScrollableTabsList } from "@/components/base/scrollable-tabs-list"
import { FRPClientList } from "@/components/frp/frp-client-list"
import { FRPServerList } from "@/components/frp/frp-server-list"
import { WorkerList } from "@/components/worker/worker-list"
import { ServiceList } from "@/components/service/service-list"
import {
  FRPVisitorCreateAction,
  FRPVisitorList,
} from "@/components/frp/frp-visitor-list"
import type { AgentInfo } from "@/lib/pb/types_agent"

export function AgentInstances({
  agent,
  active,
}: {
  agent: AgentInfo
  active: boolean
}) {
  const { t } = useTranslation()
  const location = useLocation()
  const [params, setParams] = useSearchParams()
  const requestedType = params.get("type")
  const type =
    requestedType === "server"
      ? "gateways"
      : requestedType === "gateways" ||
          requestedType === "services" ||
          requestedType === "workers" ||
          requestedType === "visitors" ||
          requestedType === "interfaces"
        ? requestedType
        : "connectors"
  const returnTo = location.pathname + location.search
  return (
    <Tabs
      value={type}
      className="gap-4"
      onValueChange={(value) => {
        if (
          value === "connectors" ||
          value === "gateways" ||
          value === "services" ||
          value === "workers" ||
          value === "visitors" ||
          value === "interfaces"
        )
          setParams((previous) => {
            const next = new URLSearchParams(previous)
            next.set("type", value)
            return next
          })
      }}
    >
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-3">
        <ScrollableTabsList aria-label={t("agent.tabs.resources")}>
          <TabsTrigger value="connectors">{t("connector.title")}</TabsTrigger>
          <TabsTrigger value="gateways">{t("ingress.title")}</TabsTrigger>
          <TabsTrigger value="interfaces">{t("wg.interfaces")}</TabsTrigger>
          <TabsTrigger value="workers">{t("worker.title")}</TabsTrigger>
          <TabsTrigger value="services">{t("service.title")}</TabsTrigger>
          <TabsTrigger value="visitors">{t("connector.visitors")}</TabsTrigger>
        </ScrollableTabsList>
        {type === "interfaces" ? (
          <Button
            nativeButton={false}
            render={
              <Link
                to={`/wireguard/interfaces/create?agentId=${encodeURIComponent(agent.agentId)}&returnTo=${encodeURIComponent(returnTo)}`}
              />
            }
          >
            <PlusIcon data-icon="inline-start" />
            {t("wg.createInterface")}
          </Button>
        ) : type === "visitors" ? (
          <FRPVisitorCreateAction
            scope={{ agentId: agent.agentId }}
            active={active}
          />
        ) : (
          <Button
            nativeButton={false}
            render={
              <Link
                to={`${type === "workers" ? "/workers" : type === "services" ? "/services" : `/frp/${type === "gateways" ? "servers" : "clients"}`}/create?agentId=${encodeURIComponent(agent.agentId)}&returnTo=${encodeURIComponent(returnTo)}`}
              />
            }
          >
            <PlusIcon data-icon="inline-start" />
            {t(
              type === "workers"
                ? "worker.create"
                : type === "services"
                  ? "service.create"
                  : type === "gateways"
                    ? "ingress.add"
                    : "connector.create"
            )}
          </Button>
        )}
      </div>
      <TabsContent value="interfaces">
        <InterfaceList
          agentId={agent.agentId}
          active={active && type === "interfaces"}
        />
      </TabsContent>
      <TabsContent value="connectors" keepMounted>
        <FRPClientList
          agent={agent}
          active={active && type === "connectors"}
          queryPrefix="client."
        />
      </TabsContent>
      <TabsContent value="gateways" keepMounted>
        <FRPServerList
          agent={agent}
          active={active && type === "gateways"}
          returnTo={returnTo}
          hideNodeColumn
          queryPrefix="server."
        />
      </TabsContent>
      <TabsContent value="workers" keepMounted>
        <WorkerList
          agentId={agent.agentId}
          active={active && type === "workers"}
          queryPrefix="worker."
        />
      </TabsContent>
      <TabsContent value="services" keepMounted>
        <ServiceList
          agentId={agent.agentId}
          showConnector
          embedded
          active={active && type === "services"}
          queryPrefix="service."
        />
      </TabsContent>
      <TabsContent value="visitors" keepMounted>
        <FRPVisitorList
          scope={{ agentId: agent.agentId }}
          active={active && type === "visitors"}
        />
      </TabsContent>
    </Tabs>
  )
}
