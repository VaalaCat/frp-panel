import { useId, useState } from "react"
import type { FormEvent } from "react"
import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import {
  useIsMutating,
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import { InfoIcon, RefreshCwIcon, UploadIcon } from "lucide-react"
import { getAgent, upgradeAgent } from "@/lib/api/agent"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { GetAgentRequest, UpgradeAgentRequest } from "@/lib/pb/api_agent"
import type { AgentInfo } from "@/lib/pb/types_agent"
import { getAgentConnectionStatus } from "@/lib/agent-connection"
import {
  agentDetailOptions,
  agentMutationKey,
  agentUpgradeMutationKey,
  agentStatusOptions,
} from "@/lib/query/agent"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { AgentCombobox } from "./agent-combobox"
import { platformOptions } from "@/lib/query/platform"
import {
  $connectionPreferences,
  resolveConnectionPreferences,
} from "@/lib/connection-preferences"
import { RequestError } from "@/components/base/request-error"
import { ResourceStatusBadge } from "@/components/base/status-badge"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Spinner } from "@/components/ui/spinner"

const textFieldLabels = {
  version: "agentUpgrade.version",
  downloadUrl: "agentUpgrade.downloadUrl",
  githubProxy: "agentUpgrade.githubProxy",
  httpProxy: "agentUpgrade.httpProxy",
  serviceName: "agentUpgrade.serviceName",
} as const

type AgentUpgradeDialogProps = {
  agents: AgentInfo[]
  open: boolean
  onOpenChange: (open: boolean) => void
  defaultGithubProxy?: string
  allowSelection?: boolean
}

export function AgentUpgradeDialog(props: AgentUpgradeDialogProps) {
  const pending = useIsMutating({ mutationKey: agentUpgradeMutationKey }) > 0
  return (
    <Dialog
      open={props.open}
      onOpenChange={(open) => {
        if (!pending) props.onOpenChange(open)
      }}
    >
      {props.open && <AgentUpgradeForm {...props} />}
    </Dialog>
  )
}

function AgentUpgradeForm({
  agents,
  onOpenChange,
  defaultGithubProxy,
  allowSelection = false,
}: AgentUpgradeDialogProps) {
  const { t } = useTranslation()
  const id = useId()
  const client = useQueryClient()
  const session = useStore($session)
  const preferences = useStore($connectionPreferences)
  const platform = useQuery(platformOptions)
  const proxyDefault = preferences.useServerGithubProxy
    ? resolveConnectionPreferences(platform.data).githubProxyUrl
    : preferences.githubProxyUrl
  const [sessionOrigin] = useState(session)
  const sessionCurrent =
    session.user === sessionOrigin.user &&
    (!!sessionOrigin.user || session.token === sessionOrigin.token)
  const [targets, setTargets] = useState<string[]>(
    allowSelection ? [] : agents.map((agent) => agent.agentId)
  )
  const [source, setSource] = useState("release")
  const [version, setVersion] = useState("latest")
  const [downloadUrl, setDownloadUrl] = useState("")
  const [useGithubProxy, setUseGithubProxy] = useState(true)
  const [githubProxyDraft, setGithubProxy] = useState<string>()
  const githubProxy = githubProxyDraft ?? defaultGithubProxy ?? proxyDefault
  const [httpProxy, setHttpProxy] = useState("")
  const [serviceName, setServiceName] = useState("frpp-agent-v02")
  const [backup, setBackup] = useState(true)
  const [restartService, setRestartService] = useState(true)
  const [invalid, setInvalid] = useState<Record<string, string>>({})
  const [outcome, setOutcome] = useState<"accepted" | "uncertain">()
  const mutation = useMutation({
    mutationKey: agentUpgradeMutationKey,
    retry: false,
    mutationFn: async ({
      request,
      targetAgents,
    }: {
      request: UpgradeAgentRequest
      targetAgents: AgentInfo[]
    }) => {
      const records = await Promise.all(
        targetAgents.map((agent) =>
          getAgent(GetAgentRequest.create({ agentId: agent.agentId }))
        )
      )
      if (!isSessionCurrent(sessionOrigin))
        throw Error(t("agentUpgrade.sessionChanged"))
      for (let index = 0; index < targetAgents.length; index++) {
        const before = targetAgents[index]
        const fresh = records[index].agent
        if (
          !fresh?.connection?.online ||
          !fresh.connection.sessionId ||
          fresh.connection.sessionId !== before.connection?.sessionId ||
          client.isMutating({ mutationKey: agentMutationKey(before.agentId) })
        )
          throw Error(
            t("agentUpgrade.connectionChanged", { name: before.name })
          )
      }
      // 下发后失败也可能已有部分节点受理，重试由用户明确触发。
      setOutcome("uncertain")
      return upgradeAgent(request)
    },
    onSuccess: () => {
      if (isSessionCurrent(sessionOrigin)) setOutcome("accepted")
    },
    onSettled: () => {
      if (!isSessionCurrent(sessionOrigin)) return
      return client.invalidateQueries({ queryKey: ["agents"] })
    },
  })
  const busy = useIsMutating({ mutationKey: agentUpgradeMutationKey }) > 0
  const locked = busy || outcome === "accepted" || !sessionCurrent
  const records = useQueries({
    queries: targets.map((agentId) => ({
      ...agentDetailOptions(agentId),
      enabled: !busy && sessionCurrent,
    })),
  })
  const probes = useQueries({
    queries: targets.map((agentId, index) => {
      const connection = records[index].data?.agent?.connection
      return {
        ...agentStatusOptions(agentId, connection?.sessionId ?? ""),
        enabled:
          !busy &&
          sessionCurrent &&
          records[index].isSuccess &&
          !!connection?.online,
      }
    }),
  })
  const refreshing =
    records.some((record) => record.isFetching) ||
    probes.some((probe) => probe.isFetching)
  function refresh() {
    for (const record of records) void record.refetch()
    for (const probe of probes) if (probe.isEnabled) void probe.refetch()
  }
  function submit(event: FormEvent) {
    event.preventDefault()
    if (
      locked ||
      client.isMutating({ mutationKey: agentUpgradeMutationKey }) ||
      targets.some((agentId) =>
        client.isMutating({ mutationKey: agentMutationKey(agentId) })
      )
    )
      return
    const issues: Record<string, string> = {}
    const targetAgents = records.flatMap((record) =>
      record.isSuccess && record.data.agent ? [record.data.agent] : []
    )
    if (
      !targets.length ||
      targets.length > 100 ||
      targetAgents.length !== targets.length ||
      targetAgents.some(
        (agent) => !agent.connection?.online || !agent.connection.sessionId
      )
    )
      issues.targets = t("agentUpgrade.selectOnlineNodes")
    for (const [field, value] of [
      ["downloadUrl", source === "url" ? downloadUrl.trim() : ""],
      [
        "githubProxy",
        source === "release" && useGithubProxy ? githubProxy.trim() : "",
      ],
      ["httpProxy", httpProxy.trim()],
    ]) {
      if (!value && field !== "downloadUrl") continue
      if (!value && source !== "url") continue
      try {
        const url = new URL(value)
        if (!["http:", "https:"].includes(url.protocol)) throw Error()
      } catch {
        issues[field] = t("agentUpgrade.invalidUrl")
      }
    }
    setInvalid(issues)
    if (Object.keys(issues).length) return
    mutation.mutate({
      targetAgents,
      request: UpgradeAgentRequest.create({
        agentIds: [...new Set(targets)],
        version: source === "release" ? version.trim() || "latest" : undefined,
        downloadUrl: source === "url" ? downloadUrl.trim() : undefined,
        useGithubProxy: source === "release" && useGithubProxy,
        githubProxy:
          source === "release" && useGithubProxy
            ? githubProxy.trim() || undefined
            : undefined,
        httpProxy: httpProxy.trim() || undefined,
        serviceName: serviceName.trim(),
        backup,
        restartService,
      }),
    })
  }
  function textField(
    field: keyof typeof textFieldLabels,
    value: string,
    change: (value: string) => void,
    placeholder?: string
  ) {
    return (
      <Field data-invalid={!!invalid[field]} data-disabled={locked}>
        <FieldLabel className="text-ui" htmlFor={`${id}-${field}`}>
          {t(textFieldLabels[field])}
        </FieldLabel>
        <Input
          id={`${id}-${field}`}
          value={value}
          onChange={(event) => change(event.target.value)}
          disabled={locked}
          aria-invalid={!!invalid[field]}
          placeholder={placeholder}
        />
        {invalid[field] && (
          <FieldError className="text-ui">{invalid[field]}</FieldError>
        )}
      </Field>
    )
  }
  return (
    <DialogContent
      className="max-h-[calc(100dvh-2rem)] overflow-y-auto text-body sm:max-w-2xl"
      showCloseButton={!busy}
    >
      <DialogHeader>
        <DialogTitle className="text-section">
          {t("agentUpgrade.title")}
        </DialogTitle>
        <DialogDescription className="text-ui">
          {t("agentUpgrade.warning")}
        </DialogDescription>
      </DialogHeader>
      <form
        id={id}
        onSubmit={submit}
        className="flex min-w-0 flex-col gap-4"
        noValidate
      >
        <ConfigurationLayout title={t("agentUpgrade.nodes")}>
          {allowSelection && (
            <AgentCombobox
              multiple
              onlineOnly
              label={t("agentUpgrade.nodes")}
              placeholder={t("agentUpgrade.selectNodes")}
              value={targets}
              onChange={(ids) => {
                setTargets(ids)
                setInvalid({})
                mutation.reset()
                setOutcome(undefined)
              }}
              fieldError={invalid.targets}
              disabled={locked}
            />
          )}
          {!allowSelection && invalid.targets && (
            <FieldError className="text-ui">{invalid.targets}</FieldError>
          )}
          {targets.length > 0 && (
            <ul
              className="flex min-w-0 flex-col gap-3 text-table"
              aria-label={t("agentUpgrade.nodes")}
            >
              {targets.map((target, index) => {
                const record = records[index]
                const node = record.data?.agent
                const probe = probes[index]
                const connection = node?.connection
                const known = record.isSuccess && !!connection
                const reportedVersion =
                  known &&
                  connection.online &&
                  probe.isSuccess &&
                  probe.data.connection?.sessionId === connection.sessionId
                    ? probe.data.version?.gitVersion
                    : undefined
                return (
                  <li key={target} className="flex min-w-0 flex-col gap-2">
                    <div className="flex min-w-0 flex-wrap items-center gap-2">
                      <span className="min-w-0 flex-1 wrap-anywhere">
                        {node?.name ||
                          agents.find((agent) => agent.agentId === target)
                            ?.name ||
                          target}
                      </span>
                      <span>{reportedVersion || t("common.notReported")}</span>
                      <ResourceStatusBadge
                        status={getAgentConnectionStatus(
                          record.isSuccess ? node : undefined
                        )}
                      />
                    </div>
                    {!!record.error && (
                      <RequestError
                        error={record.error}
                        onRetry={() => void record.refetch()}
                      />
                    )}
                    {!!probe.error && (
                      <RequestError
                        error={probe.error}
                        onRetry={() => void probe.refetch()}
                      />
                    )}
                  </li>
                )
              })}
            </ul>
          )}
          <FieldDescription className="text-ui">
            {t("agentUpgrade.nodesHint")}
          </FieldDescription>
        </ConfigurationLayout>
        <ConfigurationLayout title={t("agentUpgrade.downloadSettings")}>
          <Field data-disabled={locked}>
            <FieldLabel className="text-ui" htmlFor={`${id}-source`}>
              {t("agentUpgrade.source")}
            </FieldLabel>
            <Select
              value={source}
              onValueChange={(value) => setSource(value ?? "release")}
              disabled={locked}
              items={[
                { value: "release", label: t("agentUpgrade.release") },
                { value: "url", label: t("agentUpgrade.directUrl") },
              ]}
            >
              <SelectTrigger id={`${id}-source`} className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value="release">
                    {t("agentUpgrade.release")}
                  </SelectItem>
                  <SelectItem value="url">
                    {t("agentUpgrade.directUrl")}
                  </SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
          </Field>
          {source === "release"
            ? textField("version", version, setVersion, "latest")
            : textField(
                "downloadUrl",
                downloadUrl,
                setDownloadUrl,
                "https://example.com/frpp"
              )}
          {source === "release" && (
            <>
              <Field orientation="horizontal" data-disabled={locked}>
                <Checkbox
                  id={`${id}-useGithubProxy`}
                  checked={useGithubProxy}
                  onCheckedChange={setUseGithubProxy}
                  disabled={locked}
                />
                <FieldLabel
                  className="text-ui"
                  htmlFor={`${id}-useGithubProxy`}
                >
                  {t("agentUpgrade.useGithubProxy")}
                </FieldLabel>
              </Field>
              {useGithubProxy &&
                textField("githubProxy", githubProxy, setGithubProxy)}
            </>
          )}
          {textField(
            "httpProxy",
            httpProxy,
            setHttpProxy,
            "http://127.0.0.1:7890"
          )}
        </ConfigurationLayout>
        <ConfigurationLayout title={t("agentUpgrade.serviceSettings")}>
          {textField(
            "serviceName",
            serviceName,
            setServiceName,
            "frpp-agent-v02"
          )}
          <FieldDescription className="text-ui">
            {t("agentUpgrade.serviceHint")}
          </FieldDescription>
          <FieldGroup className="gap-3">
            <Field orientation="horizontal" data-disabled={locked}>
              <Checkbox
                id={`${id}-backup`}
                checked={backup}
                onCheckedChange={setBackup}
                disabled={locked}
              />
              <FieldLabel className="text-ui" htmlFor={`${id}-backup`}>
                {t("agentUpgrade.backup")}
              </FieldLabel>
            </Field>
            <Field orientation="horizontal" data-disabled={locked}>
              <Checkbox
                id={`${id}-restart`}
                checked={restartService}
                onCheckedChange={setRestartService}
                disabled={locked}
              />
              <FieldLabel className="text-ui" htmlFor={`${id}-restart`}>
                {t("agentUpgrade.restartService")}
              </FieldLabel>
            </Field>
          </FieldGroup>
        </ConfigurationLayout>
        {!sessionCurrent && (
          <RequestError error={Error(t("agentUpgrade.sessionChanged"))} />
        )}
        {sessionCurrent && !!mutation.error && (
          <RequestError error={mutation.error} />
        )}
        {outcome && !busy && sessionCurrent && (
          <Alert>
            <InfoIcon />
            <AlertTitle className="text-section">
              {t(
                outcome === "accepted"
                  ? "agentUpgrade.accepted"
                  : "agentUpgrade.uncertain"
              )}
            </AlertTitle>
            <AlertDescription className="text-ui">
              {t(
                outcome === "accepted"
                  ? "agentUpgrade.acceptedHint"
                  : "agentUpgrade.uncertainHint"
              )}
            </AlertDescription>
          </Alert>
        )}
      </form>
      <DialogFooter>
        {targets.length > 0 && (
          <Button
            type="button"
            variant="outline"
            disabled={busy || refreshing || !sessionCurrent}
            onClick={refresh}
          >
            <RefreshCwIcon data-icon="inline-start" />
            {t("agentUpgrade.refreshStatus")}
          </Button>
        )}
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={() => onOpenChange(false)}
        >
          {t(
            outcome === "accepted"
              ? "agentUpgrade.close"
              : "common.actions.cancel"
          )}
        </Button>
        {outcome !== "accepted" && (
          <Button
            type="submit"
            form={id}
            disabled={
              locked ||
              !targets.length ||
              (outcome === "uncertain" && refreshing)
            }
          >
            {busy ? (
              <Spinner data-icon="inline-start" />
            ) : (
              <UploadIcon data-icon="inline-start" />
            )}
            {t(
              outcome === "uncertain"
                ? "agentUpgrade.retryConfirm"
                : "agentUpgrade.confirm"
            )}
          </Button>
        )}
      </DialogFooter>
    </DialogContent>
  )
}
