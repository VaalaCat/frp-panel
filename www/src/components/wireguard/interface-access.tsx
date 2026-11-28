import { useState } from "react"
import { useTranslation } from "react-i18next"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { PlusIcon } from "lucide-react"
import { Endpoint, type WireGuardConfig } from "@/lib/pb/types_wg"
import {
  interfaceEndpointsOptions,
  wireguardMutationOptions,
} from "@/lib/query/wireguard"
import { endpointURI, parseEndpoint } from "@/lib/wireguard-configuration"
import { OverviewSection } from "@/components/base/detail-overview"
import { DataTable, DataTableId } from "@/components/base/data-table"
import { DataTableActions } from "@/components/base/data-table-actions"
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu"
import { FormInput } from "@/components/base/form-input"
import { RequestError } from "@/components/base/request-error"
import { notifyFailure, notifySuccess } from "@/lib/notify"
import { useMountedRef } from "@/hooks/use-mounted-ref"
import { DeleteImpactDialog } from "@/components/base/delete-impact-dialog"
import { useDeleteImpact } from "@/lib/query/delete-impact"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogFooter,
} from "@/components/ui/dialog"
export function InterfaceAccess({ config }: { config: WireGuardConfig }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const query = useQuery({
    ...interfaceEndpointsOptions(config.uuid),
    enabled: config.memberKind !== "external",
  })
  const mutation = useMutation(wireguardMutationOptions(client))
  const [draft, setDraft] = useState<Endpoint>()
  const [uri, setUri] = useState("")
  const [invalid, setInvalid] = useState("")
  const [failure, setFailure] = useState<unknown>()
  const mounted = useMountedRef()
  const [deleting, setDeleting] = useState<Endpoint>()
  const deleteImpact = useDeleteImpact(undefined) // 删除访问地址不影响其他资源
  function resetFeedback() {
    setInvalid("")
    setFailure(undefined)
  }
  async function save(event: React.SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    if (mutation.isPending || !draft) return
    resetFeedback()
    let endpoint: Endpoint
    try {
      endpoint = {
        ...draft,
        ...parseEndpoint(uri, config.id, config.agentId),
        wireguardUuid: config.uuid,
      }
      if (config.backendType === "kernel" && endpoint.type !== "udp")
        throw new Error("wg.kernelUdpOnly")
    } catch (error) {
      setInvalid(error instanceof Error ? error.message : "wg.invalidEndpoint")
      return
    }
    try {
      await mutation.mutateAsync({
        action: draft.id ? "updateEndpoint" : "createEndpoint",
        endpoint,
      })
      setDraft(undefined)
    } catch (error) {
      if (mounted.current) setFailure(error)
      else notifyFailure(error, t)
    }
  }
  return (
    <OverviewSection
      title={t("wg.access")}
      actions={
        config.memberKind !== "external" && (
          <Button
            variant="outline"
            onClick={() => {
              setDraft(
                Endpoint.create({
                  wireguardId: config.id,
                  wireguardUuid: config.uuid,
                  agentId: config.agentId,
                })
              )
              setUri("")
              resetFeedback()
            }}
          >
            <PlusIcon data-icon="inline-start" />
            {t("wg.addEndpoint")}
          </Button>
        )
      }
    >
      {config.memberKind === "external" ? (
        <p className="text-ui color-muted">{t("wg.externalAccess")}</p>
      ) : (
        <DataTable
          caption={t("wg.access")}
          result={
            query.error
              ? { state: "error", error: query.error, rows: query.data }
              : query.data
                ? { state: "ready", rows: query.data }
                : { state: "loading" }
          }
          getRowId={(endpoint) => endpoint.uuid}
          onRetry={() => void query.refetch()}
          empty={t("wg.noEndpoints")}
          columns={[
            {
              id: "uri",
              header: t("entities.endpoint.name"),
              cell: (endpoint) => (
                <span className="wrap-anywhere whitespace-normal">
                  {endpointURI(endpoint)}
                </span>
              ),
            },
            {
              id: "type",
              header: t("wg.transport"),
              className: "w-px",
              cell: (endpoint) => endpoint.type.toUpperCase() || "UDP",
            },
            {
              id: "id",
              header: "ID",
              className: "w-px",
              cell: (endpoint) => <DataTableId value={endpoint.uuid} />,
            },
            {
              id: "actions",
              header: t("wg.actions"),
              className: "w-px",
              cell: (endpoint) => (
                <DataTableActions label={t("wg.actions")}>
                  <DropdownMenuGroup>
                    <DropdownMenuItem
                      onClick={() => {
                        setDraft(endpoint)
                        setUri(endpointURI(endpoint))
                        resetFeedback()
                      }}
                    >
                      {t("wg.edit")}
                    </DropdownMenuItem>
                  </DropdownMenuGroup>
                  <DropdownMenuSeparator />
                  <DropdownMenuGroup>
                    <DropdownMenuItem
                      variant="destructive"
                      onClick={() => setDeleting(endpoint)}
                    >
                      {t("common.actions.delete")}
                    </DropdownMenuItem>
                  </DropdownMenuGroup>
                </DataTableActions>
              ),
            },
          ]}
        />
      )}
      <Dialog
        open={!!draft}
        onOpenChange={(open) => {
          if (!open && !mutation.isPending) setDraft(undefined)
        }}
      >
        <DialogContent>
          <form
            className="flex min-w-0 flex-col gap-4"
            onSubmit={(event) => void save(event)}
          >
            <DialogHeader>
              <DialogTitle>
                {t(draft?.id ? "wg.edit" : "wg.addEndpoint")}
              </DialogTitle>
            </DialogHeader>
            <FormInput
              id="endpoint-uri"
              label={t("entities.endpoint.name")}
              required
              value={uri}
              placeholder={
                config.backendType === "kernel"
                  ? "udp://example.com:51820"
                  : "ws://example.com:51820/wg"
              }
              disabled={mutation.isPending}
              onChange={(event) => setUri(event.target.value)}
            />
            {invalid && (
              <p
                role="alert"
                className="text-ui wrap-anywhere color-destructive"
              >
                {t(invalid, { defaultValue: invalid })}
              </p>
            )}
            {failure !== undefined && <RequestError error={failure} />}
            <DialogFooter>
              <Button
                type="button"
                variant="outline"
                disabled={mutation.isPending}
                onClick={() => setDraft(undefined)}
              >
                {t("wg.cancel")}
              </Button>
              <Button type="submit" disabled={mutation.isPending}>
                {t("wg.apply")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
      <DeleteImpactDialog
        open={!!deleting}
        title={t("wg.deleteEndpointTitle", { name: endpointURI(deleting) })}
        description={t("entities.endpoint.name")}
        changes={[
          {
            label: t("entities.endpoint.name"),
            before: endpointURI(deleting),
            after: "—",
          },
        ]}
        impact={deleteImpact}
        pending={mutation.isPending}
        onOpenChange={(open) => {
          if (!open) setDeleting(undefined)
        }}
        // 失败由 DeleteImpactDialog 显示在弹窗内
        onDelete={async () => {
          if (!deleting) return
          await mutation.mutateAsync({
            action: "deleteEndpoint",
            id: deleting.uuid,
          })
          setDeleting(undefined)
          notifySuccess(t("edit.deleted", { name: endpointURI(deleting) }))
        }}
      />
    </OverviewSection>
  )
}
