export type AgentDeploySettings = {
  method: "run" | "docker" | "binary"
  system: "linux" | "darwin" | "windows"
  architecture: "amd64" | "arm64"
  apiUrl: string
  rpcUrl: string
  dockerImage: string
  binaryUrl: string
  binaryPath: string
  tlsRPC: boolean
  tlsSkipVerify: boolean
}
export type AgentDeployCommandInput = { settings: AgentDeploySettings } & (
  | { agentId: string; secret: string; joinToken?: never }
  | { joinToken: string; agentId?: never; secret?: never }
)
type AgentDeployIssues = Partial<
  Record<
    "apiUrl" | "rpcUrl" | "dockerImage" | "binaryUrl" | "binaryPath",
    "required" | "invalid" | "unsupportedPath"
  >
>
export type AgentDeployCommandResult =
  | { kind: "ready"; command: string; maskedCommand: string }
  | { kind: "invalid"; issues: AgentDeployIssues }

// URL 会吞掉部分控制字符，先拒绝它们，避免展示地址与执行地址不同。
const controlCharacters = /[\u0000-\u001f\u007f]/ // eslint-disable-line no-control-regex
function parseDeployURL(value: string): URL | undefined {
  if (controlCharacters.test(value)) return
  try {
    const url = new URL(value)
    if (!url.hostname || url.username || url.password) return
    if (url.port && (Number(url.port) < 1 || Number(url.port) > 65535)) return
    return url
  } catch {
    return
  }
}

export function getAgentWebSocketURL(apiUrl: string): string | undefined {
  const url = parseDeployURL(apiUrl)
  if (
    !url ||
    !["http:", "https:"].includes(url.protocol) ||
    url.search ||
    url.hash
  )
    return
  return (
    (url.protocol === "https:" ? "wss://" : "ws://") +
    url.host +
    url.pathname.replace(/\/$/, "") +
    "/api/v2/wsgrpc"
  )
}

export function resolveAgentRPCURL(rawURL: string): string {
  const url = new URL(rawURL)
  const path =
    url.protocol === "grpc:"
      ? ""
      : url.pathname && url.pathname !== "/"
        ? url.pathname
        : "/api/v2/wsgrpc"
  return url.protocol + "//" + url.host + path
}

export function buildAgentDeployCommand({
  agentId,
  secret,
  joinToken,
  settings,
}: AgentDeployCommandInput): AgentDeployCommandResult {
  const issues: AgentDeployIssues = {}
  const api = parseDeployURL(settings.apiUrl)
  const rpc = parseDeployURL(settings.rpcUrl)
  const httpSchemes = ["http:", "https:"]
  if (!settings.apiUrl.trim()) issues.apiUrl = "required"
  else if (
    !api ||
    !httpSchemes.includes(api.protocol) ||
    api.search ||
    api.hash
  )
    issues.apiUrl = "invalid"
  if (!settings.rpcUrl.trim()) issues.rpcUrl = "required"
  else if (
    !rpc ||
    !["grpc:", "ws:", "wss:"].includes(rpc.protocol) ||
    rpc.search ||
    rpc.hash ||
    (rpc.protocol === "grpc:" && !rpc.port)
  )
    issues.rpcUrl = "invalid"
  else if (rpc.protocol === "grpc:" && !["", "/"].includes(rpc.pathname))
    issues.rpcUrl = "unsupportedPath"
  if (settings.method === "docker") {
    if (!settings.dockerImage) issues.dockerImage = "required"
    else if (
      /^[-]|\s/.test(settings.dockerImage) ||
      controlCharacters.test(settings.dockerImage)
    )
      issues.dockerImage = "invalid"
  } else if (settings.method === "binary") {
    const binary = parseDeployURL(settings.binaryUrl)
    if (!settings.binaryUrl.trim()) issues.binaryUrl = "required"
    else if (!binary || !httpSchemes.includes(binary.protocol) || binary.hash)
      issues.binaryUrl = "invalid"
  } else {
    if (!settings.binaryPath.trim()) issues.binaryPath = "required"
    else if (controlCharacters.test(settings.binaryPath))
      issues.binaryPath = "invalid"
  }
  if (Object.keys(issues).length || !api || !rpc)
    return { kind: "invalid", issues }
  const powerShell =
    settings.method !== "docker" && settings.system === "windows"
  const quote = (value: string) =>
    powerShell
      ? "'" + value.replaceAll("'", "''") + "'"
      : "'" + value.replaceAll("'", "'\"'\"'") + "'"
  const rpcUrl = resolveAgentRPCURL(settings.rpcUrl)
  const apiUrl = api.href.replace(/\/$/, "")
  const tls = String(settings.tlsRPC)
  const skip = String(settings.tlsSkipVerify)
  function commandWithSecret(credential: string) {
    const args = [
      "agent",
      ...(joinToken !== undefined
        ? ["--join-token", quote(credential)]
        : ["--id", quote(agentId!), "--secret", quote(credential)]),
      "--api-url",
      quote(apiUrl),
      "--rpc-url",
      quote(rpcUrl),
    ].join(" ")
    if (settings.method === "docker") {
      const containerName =
        "frpp-agent-v02-" +
        (agentId ?? "joined").replace(/[^a-zA-Z0-9_.-]/g, "-")
      return `docker run --detach --name ${quote(containerName)} --restart unless-stopped --network host \\\n  -e AGENT_TLS_RPC=${tls} -e AGENT_TLS_INSECURE_SKIP_VERIFY=${skip} \\\n  ${quote(settings.dockerImage)} ${args}`
    }
    const filename = `frp-panel-${settings.system}-${settings.architecture}${powerShell ? ".exe" : ""}`
    const executable =
      settings.method === "run"
        ? settings.binaryPath
        : (powerShell ? ".\\" : "./") + filename
    const execution = powerShell
      ? `$env:AGENT_TLS_RPC = '${tls}'\n$env:AGENT_TLS_INSECURE_SKIP_VERIFY = '${skip}'\n& ${quote(executable)} ${args}`
      : `AGENT_TLS_RPC=${tls} AGENT_TLS_INSECURE_SKIP_VERIFY=${skip} \\\n${quote(executable)} ${args}`
    if (settings.method === "run") return execution
    if (powerShell) {
      return `Invoke-WebRequest -Uri ${quote(settings.binaryUrl)} -OutFile ${quote(filename)} -ErrorAction Stop\n${execution}`
    }
    return `curl --fail --location --output ${quote(filename)} ${quote(settings.binaryUrl)} && \\\nchmod +x ${quote(filename)} && \\\n${execution}`
  }
  return {
    kind: "ready",
    command: commandWithSecret(joinToken ?? secret!),
    maskedCommand: commandWithSecret("••••••••"),
  }
}
