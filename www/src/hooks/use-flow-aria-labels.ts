import { useMemo } from "react"
import { useTranslation } from "react-i18next"
import type { ReactFlowProps } from "@xyflow/react"

export function useFlowAriaLabels(): NonNullable<
  ReactFlowProps["ariaLabelConfig"]
> {
  const { t } = useTranslation()
  return useMemo(
    () => ({
      "controls.ariaLabel": t("common.flow.controls"),
      "controls.zoomIn.ariaLabel": t("common.flow.zoomIn"),
      "controls.zoomOut.ariaLabel": t("common.flow.zoomOut"),
      "controls.fitView.ariaLabel": t("common.flow.fitView"),
    }),
    [t]
  )
}
