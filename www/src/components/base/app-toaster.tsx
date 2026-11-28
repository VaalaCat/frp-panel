import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import { Toaster } from "@/components/ui/sonner"
import { $appearance } from "@/lib/appearance/preferences"

export function AppToaster() {
  const { t } = useTranslation()
  const { mode } = useStore($appearance)
  return (
    <Toaster
      theme={mode}
      position="bottom-right"
      visibleToasts={3}
      containerAriaLabel={t("common.toast.region")}
      toastOptions={{
        closeButtonAriaLabel: t("common.toast.close"),
        classNames: {
          toast: "cn-toast",
          title: "text-body",
          description: "text-ui",
        },
      }}
    />
  )
}
