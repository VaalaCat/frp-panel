import type { Location } from "react-router"
export function getEditResourceKey(
  location: Pick<Location, "pathname" | "search">
): string {
  const params = new URLSearchParams(location.search)
  const identity =
    location.pathname.endsWith("/detail") ||
    location.pathname.endsWith("/publish")
      ? params.get("id")
      : location.pathname.endsWith("/create")
        ? `${params.get("agentId") ?? ""}:${params.get("serverId") ?? ""}:${params.get("networkId") ?? ""}:${params.get("clientId") ?? ""}`
        : ""
  return `${location.pathname}:${identity ?? ""}`
}
