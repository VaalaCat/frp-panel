import { useState } from "react"
import { useStore } from "@nanostores/react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { platformOptions } from "@/lib/query/platform"
import { invalidateAPITokens } from "@/lib/query/api-token"
import {
  $connectionPreferences,
  resolveConnectionPreferences,
} from "@/lib/connection-preferences"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { createAPIToken, signToken } from "@/lib/api/user"
import { CreateAPITokenRequest, SignTokenRequest } from "@/lib/pb/api_auth"
import {
  buildAgentDeployCommand,
  buildAgentSidecar,
  getAgentConnectionDefaults,
} from "@/lib/agent-deploy"
import type { AgentDeploySettings } from "@/lib/agent-deploy"
import { CodeBlock } from "@/components/base/code-block"
import { RequestError } from "@/components/base/request-error"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import {
  Field,
  FieldLabel,
  FieldDescription,
  FieldError,
  FieldGroup,
} from "@/components/ui/field"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectGroup,
  SelectItem,
} from "@/components/ui/select"

export function AgentJoinDialog({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto text-body sm:max-w-2xl">
        {open && <AgentJoinForm onClose={() => onOpenChange(false)} />}
      </DialogContent>
    </Dialog>
  )
}

// AgentJoinForm 收集加入参数、申请令牌并展示对应平台的输出。
function AgentJoinForm({ onClose }: { onClose: () => void }) {
  // 1. 读取表单和默认连接设置。
  const { t } = useTranslation()
  const localPreferences = useStore($connectionPreferences)
  const session = useStore($session)
  const queryClient = useQueryClient()
  const platform = useQuery(platformOptions)
  const preference = resolveConnectionPreferences(platform.data)
  const [target, setTarget] = useState<
    AgentDeploySettings["system"] | "kubernetes"
  >("linux")
  const [apiDraft, setApiDraft] = useState<string>()
  const [rpcDraft, setRpcDraft] = useState<string>()
  const [pathDraft, setPathDraft] = useState<string>()
  const [dockerImage, setDockerImage] = useState("")
  const [tokenPurpose, setTokenPurpose] = useState("")
  const [nodeName, setNodeName] = useState("")
  const [ephemeral, setEphemeral] = useState(false)
  const [expires, setExpires] = useState("24")
  const [token, setToken] = useState("")
  const [error, setError] = useState<unknown>()
  const [revealed, setRevealed] = useState(false)
  const isKubernetes = target === "kubernetes"
  const isPersistent = expires === "persistent"
  const apiUrl = apiDraft ?? preference.apiUrl
  const defaults = getAgentConnectionDefaults(apiUrl, {
    preferredRPCURL: rpcDraft ?? localPreferences.rpcUrl,
    advertisedRPCURL: platform.data?.agentRpcUrl,
    masterRPCHost: platform.data?.masterRpcHost,
    masterRPCPort: platform.data?.masterRpcPort,
    apiOverridden: apiDraft !== undefined || !!localPreferences.apiUrl,
  })
  const settings: AgentDeploySettings = {
    method: "run",
    system: isKubernetes ? "linux" : target,
    architecture: "amd64",
    apiUrl,
    rpcUrl: rpcDraft ?? defaults.rpcUrl,
    binaryPath:
      pathDraft ?? (target === "windows" ? ".\\frp-panel.exe" : "./frp-panel"),
    dockerImage,
    binaryUrl: "",
    tlsRPC: defaults.tlsRPC,
    tlsSkipVerify: defaults.tlsSkipVerify,
  }
  // 2. 校验当前平台的输出参数，并按有效期签发对应令牌。
  const join = { joinToken: token, settings, name: nodeName.trim(), ephemeral }
  const command = isKubernetes
    ? buildAgentSidecar(join)
    : buildAgentDeployCommand(join)
  const issues = command.kind === "invalid" ? command.issues : {}
  const purposeMissing = isPersistent && !tokenPurpose.trim()
  const mutation = useMutation({
    mutationKey: ["agents", "joinToken"],
    mutationFn: async (origin: typeof session) => {
      const response = await (isPersistent
        ? createAPIToken(
            CreateAPITokenRequest.create({ name: tokenPurpose.trim() })
          )
        : signToken(
            SignTokenRequest.create({
              expiresIn: BigInt(Number(expires) * 3600),
              permissions: [{ method: "POST", path: "/api/v2/agent/create" }],
            })
          ))
      if (!isSessionCurrent(origin)) return
      if (!response.token) throw Error(t("common.errors.emptyResponse"))
      setToken(response.token)
      setRevealed(false)
      if (isPersistent) void invalidateAPITokens(queryClient)
    },
  })
  async function generate() {
    if (mutation.isPending || command.kind !== "ready" || purposeMissing) return
    const origin = session
    setError(undefined)
    setToken("")
    try {
      await mutation.mutateAsync(origin)
    } catch (failure) {
      if (isSessionCurrent(origin)) setError(failure)
    }
  }
  const expirationOptions = [
    { value: "1", label: t("agentAccess.oneHour") },
    { value: "24", label: t("agentAccess.oneDay") },
    { value: "168", label: t("agentAccess.oneWeek") },
    { value: "persistent", label: t("agentAccess.persistent") },
  ]
  const deployFields = [
    { key: "apiUrl", label: t("agent.deploy.apiUrl"), setValue: setApiDraft },
    { key: "rpcUrl", label: t("agent.deploy.rpcUrl"), setValue: setRpcDraft },
    isKubernetes
      ? {
          key: "dockerImage" as const,
          label: t("agent.deploy.dockerImage"),
          setValue: setDockerImage,
        }
      : {
          key: "binaryPath" as const,
          label: t("agent.deploy.binaryPath"),
          setValue: setPathDraft,
        },
  ] as const

  // 3. 显示加入表单及可复制的输出。
  return (
    <>
      <DialogHeader>
        <DialogTitle className="text-section">
          {t("agentAccess.join")}
        </DialogTitle>
        <DialogDescription className="text-ui">
          {t("agentAccess.joinHint")}
        </DialogDescription>
      </DialogHeader>
      <FieldGroup>
        <Field>
          <FieldLabel className="text-ui">
            {t("agentAccess.outputPlatform")}
          </FieldLabel>
          <ToggleGroup
            variant="outline"
            value={[target]}
            onValueChange={(values) => {
              if (
                values[0] === "linux" ||
                values[0] === "windows" ||
                values[0] === "darwin" ||
                values[0] === "kubernetes"
              ) {
                setTarget(values[0])
                setPathDraft(undefined)
              }
            }}
          >
            <ToggleGroupItem value="linux">Linux</ToggleGroupItem>
            <ToggleGroupItem value="darwin">macOS</ToggleGroupItem>
            <ToggleGroupItem value="windows">Windows</ToggleGroupItem>
            <ToggleGroupItem value="kubernetes">Kubernetes</ToggleGroupItem>
          </ToggleGroup>
        </Field>
        {deployFields.map(({ key, label, setValue }) => (
          <Field key={key} data-invalid={!!issues[key]}>
            <FieldLabel className="text-ui" htmlFor={`join-${key}`}>
              {label}
            </FieldLabel>
            <Input
              id={`join-${key}`}
              value={settings[key]}
              required
              aria-invalid={!!issues[key]}
              onChange={(event) => setValue(event.target.value)}
            />
            {issues[key] && (
              <FieldError className="text-ui">
                {t(`agent.deploy.validation.${issues[key]}`)}
              </FieldError>
            )}
          </Field>
        ))}
        <Field>
          <FieldLabel className="text-ui">
            {t("agentAccess.expires")}
          </FieldLabel>
          <Select
            value={expires}
            disabled={mutation.isPending}
            items={expirationOptions}
            onValueChange={(value) => {
              if (value) {
                setExpires(value)
                setToken("")
                setError(undefined)
              }
            }}
          >
            <SelectTrigger aria-label={t("agentAccess.expires")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                {expirationOptions.map(({ value, label }) => (
                  <SelectItem value={value} key={value}>
                    {label}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
          <FieldDescription className="text-ui">
            {t("agentAccess.tokenPermission")}
          </FieldDescription>
        </Field>
        {isPersistent && (
          <Field>
            <FieldLabel className="text-ui" htmlFor="join-token-purpose">
              {t("agentAccess.tokenPurpose")}
            </FieldLabel>
            <Input
              id="join-token-purpose"
              value={tokenPurpose}
              required
              disabled={mutation.isPending}
              onChange={(event) => {
                setTokenPurpose(event.target.value)
                setToken("")
                setError(undefined)
              }}
            />
          </Field>
        )}
        <Field>
          <FieldLabel className="text-ui" htmlFor="join-node-name">
            {t("agentAccess.nodeName")}
          </FieldLabel>
          <Input
            id="join-node-name"
            value={nodeName}
            onChange={(event) => setNodeName(event.target.value)}
          />
          <FieldDescription className="text-ui">
            {t("agentAccess.nodeNameHint")}
          </FieldDescription>
        </Field>
        <Field orientation="horizontal">
          <Checkbox
            id="join-ephemeral"
            checked={ephemeral}
            onCheckedChange={setEphemeral}
          />
          <FieldLabel className="text-ui" htmlFor="join-ephemeral">
            {t("agentAccess.ephemeralHint")}
          </FieldLabel>
        </Field>
      </FieldGroup>
      {!!platform.error && (
        <RequestError
          error={platform.error}
          onRetry={() => void platform.refetch()}
        />
      )}
      {!!error && <RequestError error={error} />}
      {token && command.kind === "ready" && (
        <div className="flex min-w-0 flex-col gap-2">
          <Button
            className="self-end"
            variant="outline"
            onClick={() => setRevealed((value) => !value)}
          >
            {t(revealed ? "agent.deploy.hide" : "agent.deploy.reveal")}
          </Button>
          <CodeBlock
            value={command.command}
            displayValue={revealed ? command.command : command.maskedCommand}
            label={
              isKubernetes
                ? t("agentAccess.sidecarYAML")
                : t("agentAccess.joinCommand")
            }
            copyLabel={t("agent.deploy.copy")}
          />
          <p className="text-ui color-muted">{t("agentAccess.joinSaved")}</p>
        </div>
      )}
      <DialogFooter>
        <Button variant="outline" onClick={onClose}>
          {t("common.actions.cancel")}
        </Button>
        <Button
          disabled={
            mutation.isPending || command.kind !== "ready" || purposeMissing
          }
          onClick={() => void generate()}
        >
          {mutation.isPending && <Spinner aria-label={t("common.loading")} />}
          {isKubernetes
            ? t(
                token
                  ? "agentAccess.regenerateYAML"
                  : "agentAccess.generateYAML"
              )
            : t(token ? "agentAccess.regenerate" : "agentAccess.generate")}
        </Button>
      </DialogFooter>
    </>
  )
}
