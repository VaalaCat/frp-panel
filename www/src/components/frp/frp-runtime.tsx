import { useTranslation } from "react-i18next"
import { ResourceStatusBadge } from "@/components/base/status-badge"
import { getRequestErrorMessage } from "@/lib/api/request"
import type { FRPRuntimeState } from "@/lib/query/frp-runtime"
import { formatTimestamp, formatNumber } from "@/i18n"
import type { Locale } from "@/i18n"

export function FRPRuntime({ runtime }: { runtime: FRPRuntimeState }) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage as Locale
  const { response, status, diagnostics, runtimeError } = runtime
  const report = response?.runtime
  const lines = [
    ...diagnostics.filter((message) => !status.failures.includes(message)),
    ...(response && report
      ? [
          t("agent.runtime.receivedAt", {
            time:
              formatTimestamp(response.receivedAtMs, language) ??
              t("common.unknown"),
          }),
          t("agent.runtime.versions", {
            target: formatNumber(response.targetVersion, language),
            applied: formatNumber(report.appliedVersion, language),
          }),
          t("ingress.attempted", {
            version: formatNumber(report.attemptedVersion, language),
          }),
        ]
      : []),
    ...(runtimeError ? [getRequestErrorMessage(runtimeError, t)] : []),
  ]
  return (
    <ResourceStatusBadge
      status={status}
      details={
        lines.length > 0
          ? lines.map((line, index) => <p key={index}>{line}</p>)
          : undefined
      }
    />
  )
}
