import { atom } from "nanostores"
import { buildAgentDeployCommand } from "./agent-deploy"

export type ConnectionPreferences = {
  apiUrl: string
  rpcUrl: string
  useServerGithubProxy: boolean
  githubProxyUrl: string
}

export const defaultConnectionPreferences: ConnectionPreferences = {
  apiUrl: "",
  rpcUrl: "",
  useServerGithubProxy: true,
  githubProxyUrl: "",
}
const storageKey = "frp-panel.connection-preferences"
type ConnectionPreferenceIssues = Partial<
  Record<"apiUrl" | "rpcUrl" | "githubProxyUrl", "invalid" | "unsupportedPath">
>

export function getConnectionPreferenceIssues(
  preferences: ConnectionPreferences
): ConnectionPreferenceIssues {
  const deployment = buildAgentDeployCommand({
    agentId: "",
    secret: "",
    settings: {
      method: "run",
      system: "linux",
      architecture: "amd64",
      apiUrl: preferences.apiUrl.trim() || "https://panel.example.com",
      rpcUrl: preferences.rpcUrl.trim() || "grpc://panel.example.com:9882",
      dockerImage: "",
      binaryUrl: "",
      binaryPath: "./frp-panel",
      tlsRPC: true,
      tlsSkipVerify: false,
    },
  })
  const issues: ConnectionPreferenceIssues = {}
  if (deployment.kind === "invalid") {
    if (deployment.issues.apiUrl) issues.apiUrl = "invalid"
    if (deployment.issues.rpcUrl)
      issues.rpcUrl =
        deployment.issues.rpcUrl === "unsupportedPath"
          ? "unsupportedPath"
          : "invalid"
  }
  const proxy = preferences.githubProxyUrl.trim()
  if (proxy) {
    try {
      const url = new URL(proxy)
      if (
        !["http:", "https:"].includes(url.protocol) ||
        !url.hostname ||
        url.username ||
        url.password ||
        url.search ||
        url.hash ||
        /[\u0000-\u001f\u007f]/.test(proxy) // eslint-disable-line no-control-regex
      )
        issues.githubProxyUrl = "invalid"
    } catch {
      issues.githubProxyUrl = "invalid"
    }
  }
  return issues
}

function readConnectionPreferences(): ConnectionPreferences {
  const preferences = { ...defaultConnectionPreferences }
  try {
    const stored: unknown = JSON.parse(
      window.localStorage.getItem(storageKey) || "null"
    )
    if (!stored || typeof stored !== "object") return preferences
    const candidate = stored as Record<string, unknown>
    for (const key of ["apiUrl", "rpcUrl", "githubProxyUrl"] as const)
      if (typeof candidate[key] === "string")
        preferences[key] = candidate[key].trim()
    if (typeof candidate.useServerGithubProxy === "boolean")
      preferences.useServerGithubProxy = candidate.useServerGithubProxy
    for (const key of Object.keys(
      getConnectionPreferenceIssues(preferences)
    ) as (keyof ConnectionPreferenceIssues)[])
      preferences[key] = ""
  } catch {
    return preferences
  }
  return preferences
}

export const $connectionPreferences = atom<ConnectionPreferences>(
  readConnectionPreferences()
)

export function setConnectionPreferences(value: ConnectionPreferences): void {
  const preferences: ConnectionPreferences = {
    apiUrl: value.apiUrl.trim(),
    rpcUrl: value.rpcUrl.trim(),
    useServerGithubProxy: value.useServerGithubProxy,
    githubProxyUrl: value.githubProxyUrl.trim(),
  }
  if (Object.keys(getConnectionPreferenceIssues(preferences)).length)
    throw Error("Invalid connection preferences")
  // 写入成功后才发布新偏好，失败时页面继续保留未保存的草稿。
  window.localStorage.setItem(storageKey, JSON.stringify(preferences))
  $connectionPreferences.set(preferences)
}

export function resolveConnectionPreferences(platform?: {
  agentApiUrl: string
  agentRpcUrl: string
  githubProxyUrl?: string
}): { apiUrl: string; rpcUrl: string; githubProxyUrl: string } {
  const preferences = $connectionPreferences.get()
  return {
    apiUrl: preferences.apiUrl || platform?.agentApiUrl || "",
    rpcUrl: preferences.rpcUrl || platform?.agentRpcUrl || "",
    githubProxyUrl: preferences.useServerGithubProxy
      ? platform?.githubProxyUrl || ""
      : preferences.githubProxyUrl,
  }
}
