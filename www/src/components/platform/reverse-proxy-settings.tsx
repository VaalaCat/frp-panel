import { useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { RequestError } from "@/components/base/request-error"
import { Button } from "@/components/ui/button"
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field"
import { Textarea } from "@/components/ui/textarea"
import { getRuntimeConfig, updateRuntimeConfig } from "@/lib/api/platform"

// ReverseProxySettings 编辑 Master 用于 Agent 握手的来源 IP 请求头。
export function ReverseProxySettings({ userId }: { userId: string }) {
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
  const value = draft ?? saved
  const dirty = value !== saved
  const update = useMutation({
    mutationFn: updateRuntimeConfig,
    onSuccess: async (response) => {
      await client.cancelQueries({ queryKey })
      client.setQueryData(queryKey, response)
      setDraft(undefined)
    },
  })

  // 2. 按行编辑优先级，并在区块内反馈保存结果。
  return (
    <ConfigurationLayout title={t("reverseProxySettings.title")}>
      {config.isError ? (
        <RequestError
          error={config.error}
          onRetry={() => void config.refetch()}
        />
      ) : (
        <form
          className="grid gap-3"
          onSubmit={(event) => {
            event.preventDefault()
            if (config.isSuccess && dirty && !update.isPending)
              update.mutate(value.split("\n"))
          }}
        >
          <Field>
            <FieldLabel htmlFor="proxy-client-ip-headers">
              {t("reverseProxySettings.headers")}
            </FieldLabel>
            <Textarea
              id="proxy-client-ip-headers"
              value={value}
              disabled={!config.isSuccess || update.isPending}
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
              {t("reverseProxySettings.description")}
            </FieldDescription>
          </Field>
          {update.isError && <RequestError error={update.error} />}
          <div className="flex items-center justify-end gap-3">
            {update.isSuccess && (
              <p role="status" className="text-ui color-muted">
                {t("reverseProxySettings.saved")}
              </p>
            )}
            <Button
              type="submit"
              size="sm"
              disabled={!config.isSuccess || !dirty || update.isPending}
            >
              {t("ingress.apply")}
            </Button>
          </div>
        </form>
      )}
    </ConfigurationLayout>
  )
}
