import { RadioTowerIcon, Share2Icon } from "lucide-react"
import { useTranslation } from "react-i18next"
import type { WireGuardConfig, WireGuardPeerConfig } from "@/lib/pb/types_wg"
import { cidrContains } from "@/lib/wireguard-routes"

export function AllowedIPs({
  routes,
  config,
}: {
  routes: readonly string[]
  config?: WireGuardConfig | WireGuardPeerConfig
}) {
  const { t } = useTranslation()
  const address =
    config &&
    ("localAddress" in config ? config.localAddress : config.virtualIp)
  const host = address?.split("/")[0]
  const direct = host ? `${host}/${host.includes(":") ? 128 : 32}` : ""
  return (
    <div className="flex min-w-0 flex-col gap-1">
      {routes.map((route) => {
        const own = !!direct && cidrContains(direct, route)
        const advertised =
          config &&
          "advertisedRoutes" in config &&
          config.advertisedRoutes.some((cidr) => cidrContains(cidr, route))
        const label = own
          ? t("wg.directAddress")
          : advertised
            ? t("wg.directAdvertised")
            : undefined
        const Icon = own ? RadioTowerIcon : Share2Icon
        return (
          <span
            key={route}
            className="inline-flex items-start gap-1 text-table"
          >
            {label && (
              <span
                title={label}
                aria-label={label}
                className="inline-flex h-5 shrink-0 items-center"
              >
                <Icon className="size-3" />
              </span>
            )}
            <span className="wrap-anywhere">{route}</span>
          </span>
        )
      })}
      {!routes.length && "—"}
    </div>
  )
}
