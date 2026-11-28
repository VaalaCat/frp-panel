import { useMemo } from "react"
import { useQuery } from "@tanstack/react-query"
import { GetNetworkTopologyResponse } from "@/lib/pb/api_wg"
import {
  networkMembersOptions,
  networkAgentsOptions,
  networkLinksOptions,
  networkTopologyOptions,
} from "@/lib/query/wireguard"
import { pairConnections } from "@/lib/wireguard-connections"
export function useNetworkData(
  id: string,
  active = true,
  membersActive = true
) {
  const members = useQuery({
    ...networkMembersOptions(id),
    enabled: membersActive && !!id,
  })
  const agents = useQuery({
    ...networkAgentsOptions(),
    enabled: membersActive && !!id,
  })
  const displayMembers = useMemo(
    () =>
      (members.data ?? []).map((member) =>
        member.memberKind === "external"
          ? member
          : {
              ...member,
              displayName:
                agents.data?.find((agent) => agent.agentId === member.agentId)
                  ?.name ?? member.displayName,
            }
      ),
    [members.data, agents.data]
  )
  const enabled = active && !!id && !!members.data?.length
  const links = useQuery({
    ...networkLinksOptions(id),
    enabled: active && !!id,
  })
  const planned = useQuery({ ...networkTopologyOptions(id, true), enabled })
  const candidates = useQuery({ ...networkTopologyOptions(id, false), enabled })
  const pairs = useMemo(
    () =>
      pairConnections(
        members.data ?? [],
        planned.data ?? GetNetworkTopologyResponse.create(),
        candidates.data ?? GetNetworkTopologyResponse.create(),
        links.data ?? []
      ),
    [members.data, planned.data, candidates.data, links.data]
  )
  return {
    members,
    displayMembers,
    agents,
    links,
    planned,
    candidates,
    pairs,
    error: members.error || links.error || planned.error || candidates.error,
    refresh: () =>
      Promise.all(
        id && membersActive
          ? [
              members.refetch(),
              agents.refetch(),
              ...(active ? [links.refetch()] : []),
              ...(enabled ? [planned.refetch(), candidates.refetch()] : []),
            ]
          : []
      ),
  }
}
