import { useState } from "react"
import { useStore } from "@nanostores/react"
import { useMutation, useQuery } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { platformOptions } from "@/lib/query/platform"
import {
  $connectionPreferences,
  resolveConnectionPreferences,
} from "@/lib/connection-preferences"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { signToken } from "@/lib/api/user"
import { SignTokenRequest } from "@/lib/pb/api_auth"
import {
  buildAgentDeployCommand,
  getAgentConnectionDefaults,
} from "@/lib/agent-deploy"
import type { AgentDeploySettings } from "@/lib/agent-deploy"
import { CodeBlock } from "@/components/base/code-block"
import { RequestError } from "@/components/base/request-error"
import { Button } from "@/components/ui/button"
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

function AgentJoinForm({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const localPreferences = useStore($connectionPreferences)
  const session = useStore($session)
  const platform = useQuery(platformOptions)
  const preference = resolveConnectionPreferences(platform.data)
  const [system, setSystem] = useState<AgentDeploySettings["system"]>("linux")
  const [apiDraft, setApiDraft] = useState<string>()
  const [rpcDraft, setRpcDraft] = useState<string>()
  const [pathDraft, setPathDraft] = useState<string>()
  const [expires, setExpires] = useState("24")
  const [token, setToken] = useState("")
  const [error, setError] = useState<unknown>()
  const [revealed, setRevealed] = useState(false)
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
    system,
    architecture: "amd64",
    apiUrl,
    rpcUrl: rpcDraft ?? defaults.rpcUrl,
    binaryPath:
      pathDraft ?? (system === "windows" ? ".\\frp-panel.exe" : "./frp-panel"),
    dockerImage: "",
    binaryUrl: "",
    tlsRPC: defaults.tlsRPC,
    tlsSkipVerify: defaults.tlsSkipVerify,
  }
  const command = buildAgentDeployCommand({ joinToken: token, settings })
  const issues = command.kind === "invalid" ? command.issues : {}
  const mutation = useMutation({
    mutationKey: ["agents", "joinToken"],
    mutationFn: () =>
      signToken(
        SignTokenRequest.create({
          expiresIn: BigInt(Number(expires) * 3600),
          permissions: [{ method: "POST", path: "/api/v2/agent/create" }],
        })
      ),
  })
  async function generate() {
    if (mutation.isPending || command.kind !== "ready") return
    const origin = session
    setError(undefined)
    setToken("")
    try {
      const response = await mutation.mutateAsync()
      if (!isSessionCurrent(origin)) return
      if (!response.token) throw Error(t("common.errors.emptyResponse"))
      setToken(response.token)
      setRevealed(false)
    } catch (failure) {
      if (isSessionCurrent(origin)) setError(failure)
    }
  }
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
          <FieldLabel className="text-ui">{t("agentAccess.system")}</FieldLabel>
          <ToggleGroup
            variant="outline"
            value={[system]}
            onValueChange={(values) => {
              if (
                values[0] === "linux" ||
                values[0] === "windows" ||
                values[0] === "darwin"
              ) {
                setSystem(values[0])
                setPathDraft(undefined)
              }
            }}
          >
            <ToggleGroupItem value="linux">Linux</ToggleGroupItem>
            <ToggleGroupItem value="darwin">macOS</ToggleGroupItem>
            <ToggleGroupItem value="windows">Windows</ToggleGroupItem>
          </ToggleGroup>
        </Field>
        {(["apiUrl", "rpcUrl", "binaryPath"] as const).map((key) => (
          <Field key={key} data-invalid={!!issues[key]}>
            <FieldLabel className="text-ui" htmlFor={`join-${key}`}>
              {t(`agent.deploy.${key}`)}
            </FieldLabel>
            <Input
              id={`join-${key}`}
              value={settings[key]}
              aria-invalid={!!issues[key]}
              onChange={(event) =>
                (key === "apiUrl"
                  ? setApiDraft
                  : key === "rpcUrl"
                    ? setRpcDraft
                    : setPathDraft)(event.target.value)
              }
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
            items={[
              { value: "1", label: t("agentAccess.oneHour") },
              { value: "24", label: t("agentAccess.oneDay") },
              { value: "168", label: t("agentAccess.oneWeek") },
            ]}
            onValueChange={(value) => {
              if (value) {
                setExpires(value)
                setToken("")
              }
            }}
          >
            <SelectTrigger aria-label={t("agentAccess.expires")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                {["1", "24", "168"].map((value) => (
                  <SelectItem value={value} key={value}>
                    {t(
                      value === "1"
                        ? "agentAccess.oneHour"
                        : value === "24"
                          ? "agentAccess.oneDay"
                          : "agentAccess.oneWeek"
                    )}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
          <FieldDescription className="text-ui">
            {t("agentAccess.tokenPermission")}
          </FieldDescription>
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
            label={t("agentAccess.joinCommand")}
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
          disabled={mutation.isPending || command.kind !== "ready"}
          onClick={() => void generate()}
        >
          {mutation.isPending && <Spinner aria-label={t("common.loading")} />}
          {t(token ? "agentAccess.regenerate" : "agentAccess.generate")}
        </Button>
      </DialogFooter>
    </>
  )
}
