import { useState } from "react"
import { useStore } from "@nanostores/react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { formatTimestamp, type Locale } from "@/i18n"
import { DataTable, type DataTableColumn } from "@/components/base/data-table"
import { DataTableActions } from "@/components/base/data-table-actions"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { ListEmpty } from "@/components/base/list-empty"
import { RequestError } from "@/components/base/request-error"
import { StatusBadge } from "@/components/base/status-badge"
import {
  DropdownMenuGroup,
  DropdownMenuItem,
} from "@/components/ui/dropdown-menu"
import { FieldDescription } from "@/components/ui/field"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { revokeAPIToken } from "@/lib/api/user"
import { notifySuccess } from "@/lib/notify"
import type { APITokenInfo } from "@/lib/pb/api_auth"
import { apiTokenOptions, invalidateAPITokens } from "@/lib/query/api-token"
import { updateOverflowTitle } from "@/lib/utils"

// APITokenSettings 展示当前账户的令牌并处理撤销确认。
export function APITokenSettings() {
  // 1. 读取当前账户的列表并准备撤销请求。
  const { t, i18n } = useTranslation()
  const language = i18n.language as Locale
  const session = useStore($session)
  const client = useQueryClient()
  const tokens = useQuery(apiTokenOptions)
  const [selectedToken, setSelectedToken] = useState<APITokenInfo>()
  const revoke = useMutation({
    mutationFn: ({ id }: { id: string; origin: typeof session }) =>
      revokeAPIToken({ id }),
    onSuccess: (_, { origin }) => {
      if (!isSessionCurrent(origin)) return
      setSelectedToken(undefined)
      notifySuccess(t("apiTokens.revoked"))
      return invalidateAPITokens(client)
    },
  })

  // 2. 显示令牌用途、权限和列表读取时的状态。
  const columns: DataTableColumn<APITokenInfo>[] = [
    {
      id: "name",
      header: t("apiTokens.purpose"),
      cell: (token) => (
        <div className="max-w-64 truncate" onMouseEnter={updateOverflowTitle}>
          {token.name}
        </div>
      ),
    },
    {
      id: "permissions",
      header: t("apiTokens.permissions"),
      cell: (token) =>
        token.permissions
          .map(
            ({ method, path }) => `${method} ${path?.replace(/^\^|\$$/g, "")}`
          )
          .join(", "),
    },
    {
      id: "createdAt",
      header: t("apiTokens.createdAt"),
      cell: (token) => formatTimestamp(token.createdAtMs, language),
    },
    {
      id: "lastUsedAt",
      header: t("apiTokens.lastUsedAt"),
      cell: (token) =>
        token.lastUsedAtMs === undefined
          ? t("apiTokens.neverUsed")
          : formatTimestamp(token.lastUsedAtMs, language),
    },
    {
      id: "expiresAt",
      header: t("apiTokens.expiresAt"),
      cell: (token) =>
        token.expiresAtMs === undefined
          ? t("apiTokens.neverExpires")
          : formatTimestamp(token.expiresAtMs, language),
    },
    {
      id: "status",
      header: t("apiTokens.status"),
      cell: (token) => {
        if (token.revokedAtMs !== undefined)
          return (
            <StatusBadge tone="destructive">
              {t("apiTokens.revoked")}
            </StatusBadge>
          )
        if (
          token.expiresAtMs !== undefined &&
          token.expiresAtMs <= tokens.dataUpdatedAt
        )
          return (
            <StatusBadge tone="neutral">{t("apiTokens.expired")}</StatusBadge>
          )
        return <StatusBadge tone="success">{t("apiTokens.valid")}</StatusBadge>
      },
    },
    {
      id: "actions",
      header: t("apiTokens.actions"),
      cell: (token) => (
        <DataTableActions
          label={t("apiTokens.actionsFor", { name: token.name })}
          disabled={token.revokedAtMs !== undefined || revoke.isPending}
        >
          <DropdownMenuGroup>
            <DropdownMenuItem
              variant="destructive"
              onClick={() => {
                revoke.reset()
                setSelectedToken(token)
              }}
            >
              {t("apiTokens.revoke")}
            </DropdownMenuItem>
          </DropdownMenuGroup>
        </DataTableActions>
      ),
    },
  ]

  // 3. 渲染设置分节和撤销确认。
  return (
    <ConfigurationLayout title={t("apiTokens.title")}>
      <FieldDescription className="text-ui">
        {t("apiTokens.description")}
      </FieldDescription>
      <DataTable
        caption={t("apiTokens.title")}
        columns={columns}
        getRowId={(token) => token.id}
        result={
          tokens.isError
            ? { state: "error", error: tokens.error, rows: tokens.data?.tokens }
            : tokens.isPending
              ? { state: "loading" }
              : { state: "ready", rows: tokens.data.tokens }
        }
        empty={
          <ListEmpty
            filtered={false}
            title={t("apiTokens.empty")}
            noMatchTitle=""
            onClearFilters={() => {}}
          />
        }
        onRetry={() => void tokens.refetch()}
      />
      <ConfigurationChangeDialog
        open={!!selectedToken}
        title={t("apiTokens.revokeTitle", { name: selectedToken?.name ?? "" })}
        description={t("apiTokens.revokeHint")}
        changes={[]}
        preview={revoke.isError && <RequestError error={revoke.error} />}
        confirmLabel={t("apiTokens.revoke")}
        pending={revoke.isPending}
        destructive
        onConfirm={() => {
          if (selectedToken && isSessionCurrent(session))
            revoke.mutate({ id: selectedToken.id, origin: session })
        }}
        onOpenChange={(open) => {
          if (!open) setSelectedToken(undefined)
        }}
      />
    </ConfigurationLayout>
  )
}
