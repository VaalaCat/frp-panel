import { request } from "./request"
import type { RequestOptions } from "./request"
import {
  CreateAgentRequest,
  CreateAgentResponse,
  DeleteAgentRequest,
  DeleteAgentResponse,
  GetAgentCertRequest,
  GetAgentCertResponse,
  GetAgentMetricsResponse,
  GetAgentRequest,
  GetAgentResponse,
  GetAgentStatusResponse,
  InstallAgentWorkerdRequest,
  ListAgentsRequest,
  ListAgentsResponse,
  StartAgentRequest,
  StartAgentResponse,
  StopAgentRequest,
  StopAgentResponse,
  UpgradeAgentRequest,
} from "../pb/api_agent"
import { CommonResponse } from "../pb/common"

export function getAgentCert(
  req: GetAgentCertRequest,
  options?: RequestOptions
): Promise<GetAgentCertResponse> {
  return request(
    "/api/v2/agent/cert",
    "POST",
    GetAgentCertRequest,
    GetAgentCertResponse,
    req,
    options
  )
}

export function createAgent(
  req: CreateAgentRequest,
  options?: RequestOptions
): Promise<CreateAgentResponse> {
  return request(
    "/api/v2/agent/create",
    "POST",
    CreateAgentRequest,
    CreateAgentResponse,
    req,
    options
  )
}

export function deleteAgent(
  req: DeleteAgentRequest,
  options?: RequestOptions
): Promise<DeleteAgentResponse> {
  return request(
    "/api/v2/agent/delete",
    "POST",
    DeleteAgentRequest,
    DeleteAgentResponse,
    req,
    options
  )
}

export function getAgentStatus(
  req: GetAgentRequest,
  options?: RequestOptions
): Promise<GetAgentStatusResponse> {
  return request(
    "/api/v2/agent/status",
    "POST",
    GetAgentRequest,
    GetAgentStatusResponse,
    req,
    options
  )
}

export function getAgent(
  req: GetAgentRequest,
  options?: RequestOptions
): Promise<GetAgentResponse> {
  return request(
    "/api/v2/agent/get",
    "POST",
    GetAgentRequest,
    GetAgentResponse,
    req,
    options
  )
}

// getAgentMetrics 读取当前账户指定节点的资源样本窗口。
export function getAgentMetrics(
  req: GetAgentRequest,
  options?: RequestOptions
): Promise<GetAgentMetricsResponse> {
  return request(
    "/api/v2/agent/metrics",
    "POST",
    GetAgentRequest,
    GetAgentMetricsResponse,
    req,
    options
  )
}

export function listAgents(
  req: ListAgentsRequest,
  options?: RequestOptions
): Promise<ListAgentsResponse> {
  return request(
    "/api/v2/agent/list",
    "POST",
    ListAgentsRequest,
    ListAgentsResponse,
    req,
    options
  )
}

export function startAgent(
  req: StartAgentRequest,
  options?: RequestOptions
): Promise<StartAgentResponse> {
  return request(
    "/api/v2/agent/start",
    "POST",
    StartAgentRequest,
    StartAgentResponse,
    req,
    options
  )
}

export function upgradeAgent(
  req: UpgradeAgentRequest,
  options?: RequestOptions
): Promise<CommonResponse> {
  return request(
    "/api/v2/agent/upgrade",
    "POST",
    UpgradeAgentRequest,
    CommonResponse,
    req,
    options
  )
}

export function installAgentWorkerd(
  req: InstallAgentWorkerdRequest,
  options?: RequestOptions
): Promise<CommonResponse> {
  return request(
    "/api/v2/agent/install_workerd",
    "POST",
    InstallAgentWorkerdRequest,
    CommonResponse,
    req,
    options
  )
}

export function stopAgent(
  req: StopAgentRequest,
  options?: RequestOptions
): Promise<StopAgentResponse> {
  return request(
    "/api/v2/agent/stop",
    "POST",
    StopAgentRequest,
    StopAgentResponse,
    req,
    options
  )
}

export type AgentLogOptions = {
  packages?: string[]
  token?: string
  before?: string
  limit?: number
  follow?: boolean
}
export type AgentPTYOptions = {
  width?: number
  height?: number
  token?: string
}
export type AgentTunnelOptions = {
  net?: string
  host: string
  port: number
  token?: string
}

function agentStreamURL(
  agentID: string,
  endpoint: string,
  options: Record<string, string | number | undefined>,
  websocket = false
): URL {
  const url = new URL(
    `/api/v2/agent/${encodeURIComponent(agentID)}/${endpoint}`,
    window.location.origin
  )
  if (websocket) url.protocol = url.protocol === "https:" ? "wss:" : "ws:"
  for (const [name, value] of Object.entries(options))
    if (value !== undefined) url.searchParams.set(name, String(value))
  return url
}
export function getAgentLogURL(
  agentID: string,
  options: AgentLogOptions = {}
): URL {
  return agentStreamURL(
    agentID,
    "log",
    {
      pkgs: options.packages?.join(","),
      token: options.token,
      before: options.before,
      limit: options.limit,
      follow: options.follow === undefined ? undefined : String(options.follow),
    },
    true
  )
}
export function getAgentPTYURL(
  agentID: string,
  options: AgentPTYOptions = {}
): URL {
  return agentStreamURL(agentID, "pty", options, true)
}
export function getAgentTunnelURL(
  agentID: string,
  options: AgentTunnelOptions
): URL {
  return agentStreamURL(agentID, "tunnel/dial", options, true)
}
