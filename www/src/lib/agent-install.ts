import { buildAgentDeployCommand, resolveAgentRPCURL } from "./agent-deploy"
import type {
  AgentDeploySettings,
  AgentDeployCommandResult,
} from "./agent-deploy"

type AgentInstallInput = {
  agentId: string
  secret: string
  settings: AgentDeploySettings
}

export function agentReleaseURL(
  system: AgentDeploySettings["system"],
  architecture: AgentDeploySettings["architecture"],
  version = "latest",
  githubProxy = ""
) {
  version = version.trim() || "latest"
  const release =
    version === "latest"
      ? "latest/download"
      : `download/${encodeURIComponent(version)}`
  const url = `https://github.com/VaalaCat/frp-panel/releases/${release}/frp-panel-${system}-${architecture}${system === "windows" ? ".exe" : ""}`
  return githubProxy ? githubProxy.replace(/\/?$/, "/") + url : url
}

export function buildAgentEnvFile({
  agentId,
  secret,
  settings,
}: AgentInstallInput) {
  const quote = (value: string) =>
    '"' +
    value
      .replaceAll("\\", "\\\\")
      .replaceAll('"', '\\"')
      .replaceAll("$", "\\$")
      .replaceAll("\n", "\\n")
      .replaceAll("\r", "\\r") +
    '"'
  return [
    `AGENT_ID=${quote(agentId)}`,
    `AGENT_SECRET=${quote(secret)}`,
    `AGENT_API_URL=${quote(settings.apiUrl.replace(/\/$/, ""))}`,
    `AGENT_RPC_URL=${quote(resolveAgentRPCURL(settings.rpcUrl))}`,
    `AGENT_TLS_RPC=${settings.tlsRPC}`,
    `AGENT_TLS_INSECURE_SKIP_VERIFY=${settings.tlsSkipVerify}`,
    "",
  ].join("\n")
}

export function buildAgentInstallCommand(
  input: AgentInstallInput
): AgentDeployCommandResult {
  const { agentId, secret, settings } = input
  const checked = buildAgentDeployCommand({
    ...input,
    settings: { ...settings, method: "binary" },
  })
  if (checked.kind === "invalid") return checked
  const windows = settings.system === "windows"
  const quote = (value: string) =>
    windows
      ? "'" + value.replaceAll("'", "''") + "'"
      : "'" + value.replaceAll("'", "'\"'\"'") + "'"
  const directory = "frpp-agent-v02-" + agentId.replace(/[^a-zA-Z0-9_.-]/g, "-")
  function command(credential: string) {
    const args = [
      "agent",
      "--id",
      quote(agentId),
      "--secret",
      quote(credential),
      "--api-url",
      quote(settings.apiUrl.replace(/\/$/, "")),
      "--rpc-url",
      quote(resolveAgentRPCURL(settings.rpcUrl)),
    ].join(" ")
    const env = buildAgentEnvFile({ agentId, secret: credential, settings })
    if (windows) {
      return [
        `$frppInstallDir = Join-Path $env:ProgramData ${quote(directory)}`,
        "New-Item -ItemType Directory -Force -Path $frppInstallDir -ErrorAction Stop | Out-Null",
        "icacls $frppInstallDir /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' | Out-Null",
        "if ($LASTEXITCODE -ne 0) { throw 'Cannot protect Agent configuration' }",
        `$frppBinary = Join-Path $frppInstallDir 'frp-panel.exe'`,
        `Invoke-WebRequest -Uri ${quote(settings.binaryUrl)} -OutFile $frppBinary -ErrorAction Stop`,
        `[System.IO.File]::WriteAllText((Join-Path $frppInstallDir '.env'), ${quote(env)}, (New-Object System.Text.UTF8Encoding($false)))`,
        "Push-Location $frppInstallDir",
        `try { & $frppBinary install ${args}; if ($LASTEXITCODE -ne 0) { throw 'Installation failed' }; & $frppBinary start agent; if ($LASTEXITCODE -ne 0) { throw 'Start failed' } } finally { Pop-Location }`,
      ].join("\n")
    }
    return [
      `mkdir -p ${quote(directory)} &&`,
      `chmod 700 ${quote(directory)} &&`,
      `curl --fail --location --output ${quote(directory + "/frp-panel")} ${quote(settings.binaryUrl)} &&`,
      `chmod +x ${quote(directory + "/frp-panel")} &&`,
      `printf '%s' ${quote(env)} > ${quote(directory + "/.env")} &&`,
      `chmod 600 ${quote(directory + "/.env")} &&`,
      `(cd ${quote(directory)} && sudo ./frp-panel install ${args} && sudo ./frp-panel start agent)`,
    ].join(" \\\n")
  }
  return {
    kind: "ready",
    command: command(secret),
    maskedCommand: command("••••••••"),
  }
}
