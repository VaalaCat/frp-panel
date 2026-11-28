import { useState } from "react"
import { useMutation } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { diagnoseNetwork } from "@/lib/api/wireguard"
import {
  DiagnoseNetworkRequest,
  DiagnoseNetworkResponse,
} from "@/lib/pb/api_wg"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import { FormInput } from "@/components/base/form-input"
import { RequestError } from "@/components/base/request-error"
import { CodeBlock } from "@/components/base/code-block"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { InterfacePicker } from "./controls"
import { ExpandableTable } from "@/components/base/expandable-table"
import { StatusBadge } from "@/components/base/status-badge"
import { memberName } from "@/lib/wireguard-connections"
import { RuntimeGraphField } from "@/components/base/runtime-graph"
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible"
export function DiagnoseDialog({
  networkId,
  members,
  initialSourceId,
}: {
  networkId: string
  members: readonly WireGuardConfig[]
  initialSourceId?: number
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [source, setSource] = useState(initialSourceId ?? 0)
  const [target, setTarget] = useState(0)
  const [port, setPort] = useState("")
  const mutation = useMutation({
    mutationKey: ["wireguard", "diagnose", networkId],
    retry: false,
    mutationFn: () =>
      diagnoseNetwork(
        DiagnoseNetworkRequest.create({
          networkUuid: networkId,
          srcWireguardUuid: members.find((member) => member.id === source)
            ?.uuid,
          dstWireguardUuid: members.find((member) => member.id === target)
            ?.uuid,
          kinds: port ? ["ping", "path", "port"] : ["ping", "path"],
          port: port ? Number(port) : undefined,
        })
      ),
  })
  return (
    <>
      <Button
        variant="outline"
        onClick={() => {
          setSource(initialSourceId ?? source)
          mutation.reset()
          setOpen(true)
        }}
      >
        {t("wg.diagnose")}
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-h-[90dvh] overflow-auto">
          <DialogHeader>
            <DialogTitle>{t("wg.diagnose")}</DialogTitle>
          </DialogHeader>
          <form
            className="flex min-w-0 flex-col gap-3"
            onSubmit={(event) => {
              event.preventDefault()
              if (source && target && source !== target && !mutation.isPending)
                mutation.mutate()
            }}
          >
            <InterfacePicker
              label={t("wg.diagnoseSource")}
              value={source}
              members={members.filter(
                (member) => member.memberKind !== "external"
              )}
              disabled={mutation.isPending}
              onChange={setSource}
            />
            <InterfacePicker
              label={t("wg.diagnoseTarget")}
              value={target}
              members={members.filter((member) => member.id !== source)}
              disabled={mutation.isPending}
              onChange={setTarget}
            />
            <FormInput
              id="wg-diagnose-port"
              label={t("wg.diagnosePort")}
              type="number"
              min="1"
              max="65535"
              step="1"
              value={port}
              disabled={mutation.isPending}
              onChange={(event) => setPort(event.target.value)}
            />
            <Button
              type="submit"
              disabled={
                !source || !target || source === target || mutation.isPending
              }
            >
              {t("wg.runDiagnose")}
            </Button>
          </form>
          {mutation.error && <RequestError error={mutation.error} />}{" "}
          {mutation.isSuccess && (
            <>
              <RuntimeGraphField label={t("wg.expectedPath")}>
                {mutation.data.expectedPath
                  .map(
                    (id) =>
                      memberName(members.find((member) => member.id === id)) ||
                      mutation.data.wireguardDisplayNames[id] ||
                      String(id)
                  )
                  .join(" → ") || "—"}
              </RuntimeGraphField>
              <ExpandableTable
                caption={t("wg.diagnose")}
                rows={mutation.data.hops}
                getRowId={(hop) => String(hop.wireguardId)}
                rowLabel={(hop) =>
                  memberName(
                    members.find((member) => member.id === hop.wireguardId)
                  ) ||
                  hop.wireguardDisplayName ||
                  String(hop.wireguardId)
                }
                empty={t("wg.empty")}
                columns={[
                  {
                    id: "node",
                    header: t("wg.nodeName"),
                    cell: (hop) =>
                      memberName(
                        members.find((member) => member.id === hop.wireguardId)
                      ) ||
                      hop.wireguardDisplayName ||
                      String(hop.wireguardId),
                  },
                  {
                    id: "ip",
                    header: t("wg.address"),
                    cell: (hop) => hop.virtualIp || "—",
                  },
                  {
                    id: "status",
                    header: t("wg.diagnoseResult"),
                    cell: (hop) => (
                      <StatusBadge
                        tone={
                          !hop.error &&
                          hop.results.length &&
                          hop.results.every((result) => result.ok)
                            ? "success"
                            : "destructive"
                        }
                      >
                        {t(
                          !hop.error &&
                            hop.results.length &&
                            hop.results.every((result) => result.ok)
                            ? "wg.passed"
                            : "wg.failed"
                        )}
                      </StatusBadge>
                    ),
                  },
                ]}
                renderDetails={(hop) => (
                  <div className="flex min-w-0 flex-col gap-3">
                    {hop.error && (
                      <p
                        role="alert"
                        className="text-ui wrap-anywhere color-destructive"
                      >
                        {hop.error}
                      </p>
                    )}
                    {hop.results.map((result) => (
                      <div
                        key={result.kind}
                        className="flex min-w-0 flex-col gap-2"
                      >
                        <RuntimeGraphField label={result.kind}>
                          {t(result.ok ? "wg.passed" : "wg.failed")}
                          {result.error && (
                            <span className="ml-1 color-destructive">
                              {result.error}
                            </span>
                          )}
                        </RuntimeGraphField>
                        {result.kind !== "path" ? (
                          <RuntimeGraphField label={t("wg.latency")}>
                            {result.ok ? `${result.rttMs} ms` : "—"}
                          </RuntimeGraphField>
                        ) : (
                          <RuntimeGraphField label={t("wg.nextHop")}>
                            {result.nextHopVirtualIp || "—"}
                            {result.nextHopAgentId && (
                              <span className="ml-1">
                                {result.nextHopAgentId}
                              </span>
                            )}
                          </RuntimeGraphField>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              />
              <Collapsible>
                <CollapsibleTrigger render={<Button variant="outline" />}>
                  {t("wg.rawRuntime")}
                </CollapsibleTrigger>
                <CollapsibleContent className="mt-3">
                  <CodeBlock
                    label={t("wg.diagnose")}
                    copyLabel={t("common.actions.copyLabel", {
                      label: t("wg.diagnose"),
                    })}
                    value={DiagnoseNetworkResponse.toJsonString(mutation.data, {
                      prettySpaces: 2,
                    })}
                  />
                </CollapsibleContent>
              </Collapsible>
            </>
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}
