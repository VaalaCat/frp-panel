import { useState } from "react"
import { Link, useSearchParams } from "react-router"
import { useStore } from "@nanostores/react"
import { DownloadIcon } from "lucide-react"
import { useTranslation } from "react-i18next"
import { useQuery } from "@tanstack/react-query"
import { platformOptions } from "@/lib/query/platform"
import { downloadBlob } from "@/lib/utils"
import type { AgentInfo } from "@/lib/pb/types_agent"
import {
  buildAgentDeployCommand,
  getAgentConnectionDefaults,
  resolveAgentRPCURL,
} from "@/lib/agent-deploy"
import type { AgentDeploySettings } from "@/lib/agent-deploy"
import {
  agentReleaseURL,
  buildAgentInstallCommand,
  buildAgentEnvFile,
  resolveAgentReleaseTag,
} from "@/lib/agent-install"
import {
  $connectionPreferences,
  resolveConnectionPreferences,
} from "@/lib/connection-preferences"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  Field,
  FieldLabel,
  FieldDescription,
  FieldError,
} from "@/components/ui/field"
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectGroup,
  SelectItem,
} from "@/components/ui/select"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { Checkbox } from "@/components/ui/checkbox"
import { Alert, AlertTitle, AlertDescription } from "@/components/ui/alert"
import { RequestError } from "@/components/base/request-error"
import { CodeBlock } from "@/components/base/code-block"
import { ConfigurationLayout } from "@/components/base/configuration-layout"

export function AgentConnection({
  agent,
  secret,
  active,
}: {
  agent: AgentInfo
  secret: string
  active: boolean
}) {
  const { t } = useTranslation()
  const [, setParams] = useSearchParams()
  const [draft, setDraft] = useState<
    Partial<Omit<AgentDeploySettings, "rpcUrl">>
  >({})
  const [revealed, setRevealed] = useState(false)
  const [installService, setInstallService] = useState(false)
  const [releaseDraft, setReleaseDraft] = useState<string>()
  const [transportDraft, setTransportDraft] = useState<"grpc" | "websocket">()
  const [rpcDrafts, setRPCDrafts] = useState<
    Partial<Record<"grpc" | "websocket", string>>
  >({})
  const platform = useQuery({ ...platformOptions, enabled: active })
  const defaultReleaseTag = platform.data?.agentReleaseTag || "alpha"
  const localPreferences = useStore($connectionPreferences)
  const preference = resolveConnectionPreferences(platform.data)
  const apiUrl = draft.apiUrl ?? preference.apiUrl
  const defaults = getAgentConnectionDefaults(apiUrl, {
    preferredRPCURL: localPreferences.rpcUrl,
    transport: transportDraft,
    advertisedRPCURL: platform.data?.agentRpcUrl,
    masterRPCHost: platform.data?.masterRpcHost,
    masterRPCPort: platform.data?.masterRpcPort,
    apiOverridden: draft.apiUrl !== undefined || !!localPreferences.apiUrl,
  })
  const { transport, rpcURLs } = defaults
  const settings: AgentDeploySettings = {
    method: "run",
    system: "linux",
    architecture: "amd64",
    apiUrl,
    rpcUrl: rpcDrafts[transport] ?? defaults.rpcUrl,
    dockerImage: "",
    binaryUrl: agentReleaseURL(
      draft.system ?? "linux",
      draft.architecture ?? "amd64",
      resolveAgentReleaseTag(defaultReleaseTag, releaseDraft),
      preference.githubProxyUrl
    ),
    binaryPath: draft.system === "windows" ? ".\\frp-panel.exe" : "./frp-panel",
    tlsRPC: defaults.tlsRPC,
    tlsSkipVerify: defaults.tlsSkipVerify,
    ...draft,
  }
  function change<K extends keyof Omit<AgentDeploySettings, "rpcUrl">>(
    key: K,
    value: AgentDeploySettings[K]
  ) {
    setDraft((previous) => ({ ...previous, [key]: value }))
  }
  function changeTransport(value: string) {
    if (value !== "grpc" && value !== "websocket") return
    setTransportDraft(value)
  }
  const command = (
    installService ? buildAgentInstallCommand : buildAgentDeployCommand
  )({
    agentId: agent.agentId,
    secret,
    settings,
  })
  const issues = command.kind === "invalid" ? command.issues : {}
  function renderTextField(
    key: "apiUrl" | "rpcUrl" | "dockerImage" | "binaryUrl" | "binaryPath"
  ) {
    return (
      <Field data-invalid={!!issues[key]}>
        <FieldLabel className="text-ui" htmlFor={`deploy-${key}`}>
          {t(`agent.deploy.${key}`)}
        </FieldLabel>
        <Input
          id={`deploy-${key}`}
          value={settings[key]}
          onChange={(event) => {
            const value = event.target.value
            if (key !== "rpcUrl") {
              change(key, value)
              return
            }
            const editedTransport = /^wss?:\/\//.test(value)
              ? "websocket"
              : value.startsWith("grpc://")
                ? "grpc"
                : transport
            setTransportDraft(editedTransport)
            setRPCDrafts((previous) => ({
              ...previous,
              [editedTransport]: value,
            }))
          }}
          aria-invalid={!!issues[key]}
          placeholder={
            key === "dockerImage"
              ? "registry.example.com/frp-panel:version"
              : key === "binaryUrl"
                ? `https://downloads.example.com/frp-panel-${settings.system}-${settings.architecture}${settings.system === "windows" ? ".exe" : ""}`
                : undefined
          }
        />
        {key === "rpcUrl" && transport === "websocket" && !issues.rpcUrl && (
          <FieldDescription className="text-ui wrap-anywhere">
            {t("agent.deploy.webSocketEndpoint", {
              address: resolveAgentRPCURL(settings.rpcUrl),
            })}
          </FieldDescription>
        )}
        {key === "binaryPath" && (
          <FieldDescription className="text-ui">
            {t("agent.deploy.binaryPathHint")}
          </FieldDescription>
        )}
        {issues[key] && (
          <FieldError className="text-ui">
            {t(`agent.deploy.validation.${issues[key]}`)}
          </FieldError>
        )}
      </Field>
    )
  }
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <Alert>
        <AlertTitle className="text-section">
          {t(
            agent.connection?.online
              ? "agent.deploy.connected"
              : "agent.deploy.waiting"
          )}
        </AlertTitle>
        <AlertDescription className="text-ui">
          <p>{t("agent.deploy.connectionHint")}</p>
          {agent.connection?.online && (
            <Button
              variant="outline"
              onClick={() =>
                setParams((previous) => {
                  const next = new URLSearchParams(previous)
                  next.set("tab", "overview")
                  return next
                })
              }
            >
              {t("agent.deploy.viewInstances")}
            </Button>
          )}
        </AlertDescription>
      </Alert>
      <Field className="gap-1.5">
        <FieldLabel className="text-ui">{t("agent.deploy.method")}</FieldLabel>
        <ToggleGroup
          value={[installService ? "install" : settings.method]}
          onValueChange={(values) => {
            if (values[0] === "install") {
              setInstallService(true)
              change("method", "binary")
              return
            }
            if (
              values[0] === "run" ||
              values[0] === "docker" ||
              values[0] === "binary"
            ) {
              setInstallService(false)
              change("method", values[0])
            }
          }}
          variant="outline"
          aria-label={t("agent.deploy.method")}
          className="flex-wrap"
        >
          <ToggleGroupItem value="run">{t("agent.deploy.run")}</ToggleGroupItem>
          <ToggleGroupItem value="binary">
            {t("agent.deploy.binary")}
          </ToggleGroupItem>
          <ToggleGroupItem value="docker">Docker</ToggleGroupItem>
          <ToggleGroupItem value="install">
            {t("agentAccess.installService")}
          </ToggleGroupItem>
        </ToggleGroup>
      </Field>
      <div className="grid items-start gap-4 lg:grid-cols-2 lg:[&>[data-open]]:self-stretch">
        <ConfigurationLayout title={t("agent.deploy.connectionSettings")}>
          {!!platform.error && <RequestError error={platform.error} />}
          {renderTextField("apiUrl")}
          {renderTextField("rpcUrl")}
          <Field>
            <FieldLabel className="text-ui">
              {t("agent.deploy.transport")}
            </FieldLabel>
            <ToggleGroup
              value={[transport]}
              onValueChange={(values) => changeTransport(values[0])}
              variant="outline"
              aria-label={t("agent.deploy.transport")}
            >
              <ToggleGroupItem
                value="grpc"
                disabled={
                  transport !== "grpc" && !rpcDrafts.grpc && !rpcURLs.grpc
                }
              >
                gRPC
              </ToggleGroupItem>
              <ToggleGroupItem
                value="websocket"
                disabled={
                  transport !== "websocket" &&
                  !rpcDrafts.websocket &&
                  !rpcURLs.websocket
                }
              >
                WebSocket
              </ToggleGroupItem>
            </ToggleGroup>
            <FieldDescription className="text-ui">
              {t("agent.deploy.transportHint")}
            </FieldDescription>
          </Field>
          {transport === "grpc" && (
            <Field orientation="horizontal">
              <Checkbox
                id="deploy-tls"
                checked={settings.tlsRPC}
                onCheckedChange={(value) => change("tlsRPC", value)}
              />
              <FieldLabel className="text-ui" htmlFor="deploy-tls">
                {t("agent.deploy.tls")}
              </FieldLabel>
            </Field>
          )}
          <Field orientation="horizontal">
            <Checkbox
              id="deploy-skip"
              checked={settings.tlsSkipVerify}
              onCheckedChange={(value) => change("tlsSkipVerify", value)}
            />
            <FieldLabel className="text-ui" htmlFor="deploy-skip">
              {t("agent.deploy.skipVerify")}
            </FieldLabel>
          </Field>
        </ConfigurationLayout>
        <ConfigurationLayout title={t("agent.deploy.runtimeSettings")}>
          {settings.method !== "docker" && (
            <div
              className={
                settings.method === "binary"
                  ? "grid items-start gap-3 sm:grid-cols-2"
                  : "grid gap-3"
              }
            >
              {(["system", "architecture"] as const)
                .filter(
                  (key) => key === "system" || settings.method === "binary"
                )
                .map((key) => {
                  const values =
                    key === "system"
                      ? ["linux", "darwin", "windows"]
                      : ["amd64", "arm64"]
                  const items = values.map((value) => ({
                    value,
                    label:
                      value === "darwin"
                        ? "macOS"
                        : value === "windows"
                          ? "Windows"
                          : value === "linux"
                            ? "Linux"
                            : value,
                  }))
                  return (
                    <Field key={key}>
                      <FieldLabel className="text-ui">
                        {t(`agent.deploy.${key}`)}
                      </FieldLabel>
                      <Select
                        value={settings[key]}
                        items={items}
                        onValueChange={(value) => {
                          if (
                            key === "system" &&
                            (value === "linux" ||
                              value === "darwin" ||
                              value === "windows")
                          )
                            change("system", value)
                          else if (
                            key === "architecture" &&
                            (value === "amd64" || value === "arm64")
                          )
                            change("architecture", value)
                          else return
                          if (settings.method === "binary")
                            setDraft((previous) => {
                              const next = { ...previous }
                              delete next.binaryUrl
                              return next
                            })
                        }}
                      >
                        <SelectTrigger aria-label={t(`agent.deploy.${key}`)}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectGroup>
                            {items.map((item) => (
                              <SelectItem key={item.value} value={item.value}>
                                {item.label}
                              </SelectItem>
                            ))}
                          </SelectGroup>
                        </SelectContent>
                      </Select>
                    </Field>
                  )
                })}
            </div>
          )}
          {settings.method === "binary" && (
            <Field>
              <FieldLabel className="text-ui" htmlFor="deploy-release">
                {t("agentAccess.releaseVersion")}
              </FieldLabel>
              <Input
                id="deploy-release"
                value={releaseDraft ?? defaultReleaseTag}
                onChange={(event) => {
                  setReleaseDraft(event.target.value)
                  setDraft((previous) => {
                    const next = { ...previous }
                    delete next.binaryUrl
                    return next
                  })
                }}
                placeholder={defaultReleaseTag}
              />
              <FieldDescription className="text-ui">
                {t("agentAccess.releaseHint")}
              </FieldDescription>
            </Field>
          )}
          {renderTextField(
            settings.method === "run"
              ? "binaryPath"
              : settings.method === "docker"
                ? "dockerImage"
                : "binaryUrl"
          )}
          {settings.method !== "run" && (
            <FieldDescription className="text-ui">
              {t("agent.deploy.artifactHint")}
            </FieldDescription>
          )}
          <FieldDescription className="text-ui">
            {t(
              installService
                ? "agentAccess.installHint"
                : settings.method === "run"
                  ? "agent.deploy.runHint"
                  : settings.method === "docker"
                    ? "agent.deploy.dockerHint"
                    : "agent.deploy.binaryHint"
            )}
          </FieldDescription>
          <Link className="w-fit text-ui text-link" to="/settings/connection">
            {t("agentAccess.preferences")}
          </Link>
        </ConfigurationLayout>
      </div>
      {command.kind === "ready" && secret && (
        <div className="flex min-w-0 flex-col gap-2">
          <div className="flex flex-wrap justify-end gap-2">
            <Button
              variant="outline"
              onClick={() =>
                downloadBlob(
                  new Blob(
                    [
                      buildAgentEnvFile({
                        agentId: agent.agentId,
                        secret,
                        settings,
                      }),
                    ],
                    { type: "text/plain;charset=utf-8" }
                  ),
                  `frpp-agent-${agent.agentId}.env`
                )
              }
            >
              <DownloadIcon data-icon="inline-start" />
              {t("agentAccess.downloadEnv")}
            </Button>
            <Button
              variant="outline"
              onClick={() => setRevealed((value) => !value)}
            >
              {t(revealed ? "agent.deploy.hide" : "agent.deploy.reveal")}
            </Button>
          </div>
          <CodeBlock
            value={command.command}
            displayValue={revealed ? command.command : command.maskedCommand}
            label={t("agent.deploy.command")}
            copyLabel={t("agent.deploy.copy")}
          />
        </div>
      )}
    </div>
  )
}
