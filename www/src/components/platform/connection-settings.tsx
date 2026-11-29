import { useState } from "react"
import { useStore } from "@nanostores/react"
import { useQuery } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { ReverseProxySettings } from "@/components/platform/reverse-proxy-settings"
import { PageActions, PageLayout } from "@/components/base/page-layout"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { CopyButton } from "@/components/base/copy-button"
import { FormInput } from "@/components/base/form-input"
import { RequestError } from "@/components/base/request-error"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Field,
  FieldLabel,
  FieldDescription,
  FieldError,
} from "@/components/ui/field"
import { platformOptions } from "@/lib/query/platform"
import { $session } from "@/lib/api/session"
import {
  $connectionPreferences,
  getConnectionPreferenceIssues,
  setConnectionPreferences,
} from "@/lib/connection-preferences"

const addressFieldLabels = {
  apiUrl: "connectionSettings.apiUrl",
  rpcUrl: "connectionSettings.rpcUrl",
  githubProxyUrl: "connectionSettings.githubProxyUrl",
} as const

// ConnectionSettings 展示 Master 连接地址并保存浏览器覆盖设置。
export function ConnectionSettings() {
  // 1. 读取 Master 默认地址和本地草稿。
  const { t } = useTranslation()
  const { user } = useStore($session)
  const preferences = useStore($connectionPreferences)
  const platform = useQuery(platformOptions)
  const [draft, setDraft] = useState(preferences)
  const [error, setError] = useState<unknown>()
  const [saved, setSaved] = useState(false)
  const dirty = JSON.stringify(draft) !== JSON.stringify(preferences)
  const issues = getConnectionPreferenceIssues(draft)

  // 2. 将只读默认值与可编辑覆盖值并列呈现。
  function renderAddressField(name: keyof typeof addressFieldLabels) {
    const issue = issues[name]
    const message = issue
      ? t(
          `connectionSettings.validation.${name === "rpcUrl" && issue === "unsupportedPath" ? "rpcPath" : name}`
        )
      : ""
    const inherited =
      name === "apiUrl"
        ? platform.data?.agentApiUrl
        : name === "rpcUrl"
          ? platform.data?.agentRpcUrl
          : undefined
    const defaultLabel = t(
      name === "apiUrl"
        ? "connectionSettings.defaultApi"
        : "connectionSettings.defaultRpc"
    )
    const disabled = name === "githubProxyUrl" && draft.useServerGithubProxy
    return (
      <div className="flex min-w-0 flex-col gap-3">
        {inherited && (
          <FormInput
            id={`connection-default-${name}`}
            label={defaultLabel}
            value={inherited}
            readOnly
            action={
              <CopyButton
                value={inherited}
                label={t("common.actions.copyLabel", { label: defaultLabel })}
              />
            }
          />
        )}
        <FormInput
          id={`connection-${name}`}
          name={name}
          label={t(addressFieldLabels[name])}
          type="url"
          value={draft[name]}
          disabled={disabled}
          placeholder={
            inherited ||
            (name === "githubProxyUrl"
              ? "https://ghproxy.example.com"
              : undefined)
          }
          description={t(
            name === "githubProxyUrl"
              ? "connectionSettings.proxyHint"
              : "connectionSettings.overrideHint"
          )}
          aria-invalid={!!issue}
          aria-describedby={issue ? `connection-${name}-error` : undefined}
          ref={(input) => {
            input?.setCustomValidity(message)
          }}
          onInvalid={(event) => event.preventDefault()}
          onChange={(event) => {
            setDraft({ ...draft, [name]: event.target.value })
            setSaved(false)
            setError(undefined)
          }}
        />
        {issue && (
          <FieldError id={`connection-${name}-error`} className="text-ui">
            {message}
          </FieldError>
        )}
      </div>
    )
  }

  // 3. 应用或撤销本机的连接和下载设置。
  return (
    <PageLayout
      title={t("connectionSettings.title")}
      parent={{ label: t("navigation.settings") }}
      description={t("connectionSettings.description")}
    >
      <UnsavedChangesGuard dirty={dirty} enabled />
      <PageActions>
        <Button
          type="button"
          variant="outline"
          disabled={!dirty}
          onClick={() => {
            setDraft(preferences)
            setError(undefined)
            setSaved(false)
          }}
        >
          {t("ingress.revert")}
        </Button>
        <Button type="submit" form="connection-settings" disabled={!dirty}>
          {t("ingress.apply")}
        </Button>
      </PageActions>
      <form
        id="connection-settings"
        className="flex min-w-0 flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault()
          if (!dirty || Object.keys(issues).length) return
          try {
            setConnectionPreferences(draft)
            setDraft($connectionPreferences.get())
            setError(undefined)
            setSaved(true)
          } catch {
            setError(Error(t("connectionSettings.storageFailed")))
          }
        }}
      >
        <ConfigurationLayout title={t("connectionSettings.connection")}>
          <div className="grid items-start gap-3 sm:grid-cols-2">
            {renderAddressField("apiUrl")}
            {renderAddressField("rpcUrl")}
          </div>
          {!!platform.error && (
            <RequestError
              error={platform.error}
              onRetry={() => {
                void platform.refetch()
              }}
            />
          )}
        </ConfigurationLayout>
        <ConfigurationLayout title={t("connectionSettings.downloads")}>
          <Field orientation="horizontal">
            <Checkbox
              id="connection-server-proxy"
              checked={draft.useServerGithubProxy}
              onCheckedChange={(checked) => {
                setDraft({ ...draft, useServerGithubProxy: checked })
                setSaved(false)
                setError(undefined)
              }}
            />
            <FieldLabel className="text-ui" htmlFor="connection-server-proxy">
              {t("connectionSettings.useServerGithubProxy")}
            </FieldLabel>
          </Field>
          <FieldDescription className="text-ui wrap-anywhere">
            {t("connectionSettings.serverProxy", {
              address:
                platform.data?.githubProxyUrl || t("connectionSettings.direct"),
            })}
          </FieldDescription>
          {renderAddressField("githubProxyUrl")}
        </ConfigurationLayout>
        {!!error && <RequestError error={error} />}
        {saved && (
          <p role="status" className="text-ui color-muted">
            {t("connectionSettings.saved")}
          </p>
        )}
      </form>
      {user?.role === "admin" && (
        <ReverseProxySettings
          key={user.userID?.toString()}
          userId={user.userID?.toString() ?? ""}
        />
      )}
    </PageLayout>
  )
}
