import { AlertCircleIcon } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import {
  ApiError,
  getRequestErrorDetail,
  getRequestErrorMessage,
} from "@/lib/api/request"
import { CopyButton } from "@/components/base/copy-button"
import { useTranslation } from "react-i18next"

export function RequestError({
  error,
  onRetry,
}: {
  error: unknown
  onRetry?: () => void
}) {
  const { t } = useTranslation()
  const message = getRequestErrorMessage(error, t)
  const detail = getRequestErrorDetail(error)
  const ids =
    error instanceof ApiError
      ? [
          ["Trace ID", error.traceId],
          ["Request ID", error.requestId],
        ]
      : []
  return (
    <Alert variant="destructive">
      <AlertCircleIcon />
      <AlertTitle className="text-section">
        {t("common.errors.title")}
      </AlertTitle>
      <AlertDescription className="flex flex-col gap-2 text-ui">
        <p className="text-ui wrap-anywhere">{message}</p>
        {detail && (
          <p className="text-ui wrap-anywhere color-muted">{detail}</p>
        )}
        {ids.map(
          ([label, value]) =>
            value && (
              <div key={label} className="flex flex-wrap items-center gap-2">
                <span className="text-ui wrap-anywhere">
                  {label}：{value}
                </span>
                <CopyButton
                  value={value}
                  label={t("common.actions.copyLabel", { label })}
                />
              </div>
            )
        )}
        {onRetry && (
          <Button variant="outline" className="self-start" onClick={onRetry}>
            {t("common.actions.retry")}
          </Button>
        )}
      </AlertDescription>
    </Alert>
  )
}
