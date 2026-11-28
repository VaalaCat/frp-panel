import { useMutation } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { QRCodeSVG } from "qrcode.react"
import { getExternalDeviceConf } from "@/lib/api/wireguard"
import { GetExternalDeviceConfRequest } from "@/lib/pb/api_wg"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import { downloadBlob } from "@/lib/utils"
import { OverviewSection } from "@/components/base/detail-overview"
import { RequestError } from "@/components/base/request-error"
import { CodeBlock } from "@/components/base/code-block"
import { Button } from "@/components/ui/button"
export function ExternalConfig({ config }: { config: WireGuardConfig }) {
  const { t } = useTranslation()
  const exportConfig = useMutation({
    mutationKey: ["wireguard", "export", config.uuid],
    retry: false,
    gcTime: 0,
    mutationFn: () =>
      getExternalDeviceConf(
        GetExternalDeviceConfRequest.create({ wireguardUuid: config.uuid })
      ),
  })
  const text = exportConfig.isSuccess ? exportConfig.data.conf : undefined
  return (
    <OverviewSection title={t("wg.export")}>
      <p className="text-ui color-muted">{t("wg.exportHelp")}</p>
      {config.confStale && (
        <p className="text-ui color-warning">{t("wg.staleExport")}</p>
      )}
      <Button
        className="self-start"
        disabled={exportConfig.isPending}
        onClick={() => void exportConfig.mutate()}
      >
        {t("wg.openExport")}
      </Button>
      {exportConfig.error && <RequestError error={exportConfig.error} />}{" "}
      {text && (
        <>
          <CodeBlock
            value={text}
            label={t("wg.export")}
            copyLabel={t("common.actions.copyLabel", { label: t("wg.export") })}
          />
          <div className="w-fit bg-white p-3">
            <QRCodeSVG value={text} size={192} level="M" />
          </div>
          <p className="text-ui color-muted">{t("wg.exportInstructions")}</p>
          <Button
            variant="outline"
            className="self-start"
            onClick={() =>
              downloadBlob(
                new Blob([text], { type: "text/plain;charset=utf-8" }),
                `wireguard-${config.uuid}.conf`
              )
            }
          >
            {t("wg.download")}
          </Button>
        </>
      )}
    </OverviewSection>
  )
}
