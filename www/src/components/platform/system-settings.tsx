import { useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { PageActions } from "@/components/base/page-layout"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { RequestError } from "@/components/base/request-error"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field"
import { Textarea } from "@/components/ui/textarea"
import { getRuntimeConfig, updateRuntimeConfig } from "@/lib/api/platform"
import { platformOptions } from "@/lib/query/platform"

// SystemSettings 编辑 Agent 来源 IP 请求头和下载版本。
export function SystemSettings({ userId }: { userId: string }) {
  // 1. 读取当前配置，编辑时使用独立草稿。
  const { t } = useTranslation()
  const client = useQueryClient()
  const queryKey = ["platform", "runtimeConfig", userId]
  const config = useQuery({
    queryKey,
    queryFn: ({ signal }) => getRuntimeConfig({ signal }),
  })
  const saved = config.data?.clientIpHeaders.join("\n") ?? ""
  const [draft, setDraft] = useState<string>()
  const [tagDraft, setTagDraft] = useState<string>()
  const value = draft ?? saved
  const savedTag = config.data?.agentReleaseTag ?? ""
  const releaseTag = tagDraft ?? savedTag
  const dirty = value !== saved || releaseTag !== savedTag
  const update = useMutation({
    mutationFn: updateRuntimeConfig,
    onSuccess: async (response) => {
      await client.cancelQueries({ queryKey })
      client.setQueryData(queryKey, response)
      setDraft(undefined)
      setTagDraft(undefined)
      await client.invalidateQueries({
        queryKey: platformOptions.queryKey,
        exact: true,
      })
    },
  })
  const disabled = !config.isSuccess || update.isPending
  function changeTag(tag: string) {
    setTagDraft(tag)
    update.reset()
  }

  // 2. 按行编辑优先级，并在区块内反馈保存结果。
  return (
    <>
      <p className="text-ui color-muted">{t("systemSettings.scope")}</p>
      <UnsavedChangesGuard dirty={dirty} enabled={config.isSuccess} />
      <PageActions>
        <Button
          type="button"
          variant="outline"
          disabled={disabled || !dirty}
          onClick={() => {
            setDraft(undefined)
            setTagDraft(undefined)
            update.reset()
          }}
        >
          {t("ingress.revert")}
        </Button>
        <Button
          type="submit"
          form="system-settings"
          disabled={disabled || !dirty}
        >
          {t("ingress.apply")}
        </Button>
      </PageActions>
      {config.isError ? (
        <RequestError
          error={config.error}
          onRetry={() => void config.refetch()}
        />
      ) : (
        <form
          id="system-settings"
          className="flex min-w-0 flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault()
            if (config.isSuccess && dirty && !update.isPending)
              update.mutate({
                clientIpHeaders: value.split("\n"),
                agentReleaseTag: releaseTag,
              })
          }}
        >
          {update.isError && <RequestError error={update.error} />}
          <ConfigurationLayout title={t("systemSettings.headers")}>
            <Field>
              <FieldLabel htmlFor="proxy-client-ip-headers" className="sr-only">
                {t("systemSettings.headers")}
              </FieldLabel>
              <Textarea
                id="proxy-client-ip-headers"
                value={value}
                disabled={disabled}
                placeholder={
                  "EO-Connecting-IP\nCF-Connecting-IP\nX-Real-IP\nX-Forwarded-For"
                }
                aria-describedby="proxy-client-ip-headers-description"
                onChange={(event) => {
                  setDraft(event.target.value)
                  update.reset()
                }}
              />
              <FieldDescription id="proxy-client-ip-headers-description">
                {t("systemSettings.description")}
              </FieldDescription>
            </Field>
          </ConfigurationLayout>
          <ConfigurationLayout title={t("systemSettings.releaseTag")}>
            <Field>
              <FieldLabel htmlFor="agent-release-tag" className="sr-only">
                {t("systemSettings.releaseTag")}
              </FieldLabel>
              <Input
                id="agent-release-tag"
                value={releaseTag}
                placeholder={config.data?.defaultAgentReleaseTag || "alpha"}
                disabled={disabled}
                aria-describedby="agent-release-tag-description"
                onChange={(event) => changeTag(event.target.value)}
              />
              <FieldDescription id="agent-release-tag-description">
                {t("systemSettings.releaseTagHint")}
              </FieldDescription>
              <div className="flex flex-wrap gap-2">
                {["", "alpha", "latest"].map((tag) => (
                  <Button
                    key={tag}
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={disabled}
                    onClick={() => changeTag(tag)}
                  >
                    {tag || t("systemSettings.followMaster")}
                  </Button>
                ))}
              </div>
            </Field>
          </ConfigurationLayout>
          {update.isSuccess && (
            <p role="status" className="text-ui color-muted">
              {t("systemSettings.saved")}
            </p>
          )}
        </form>
      )}
    </>
  )
}
