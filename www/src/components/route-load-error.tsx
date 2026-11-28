import { useEffect } from "react"
import { useRouteError } from "react-router"
import { useTranslation } from "react-i18next"
import { LanguageSwitcher } from "@/components/language-switcher"
import { RequestError } from "@/components/base/request-error"
import { Button } from "@/components/ui/button"
import { isModuleLoadError } from "@/lib/route-error"

// 页面加载或渲染失败。在 Providers 之外渲染，不依赖查询和 toast。
// 只有页面模块没加载出来才提示「面板可能刚升级过」，其他错误用中性标题。
export function RouteLoadError() {
  const { t } = useTranslation()
  const error = useRouteError()
  const title = t(
    isModuleLoadError(error)
      ? "common.errors.pageLoadFailed"
      : "common.errors.pageFailed"
  )
  useEffect(() => {
    document.title = title + " · FRP Panel"
  }, [title])
  return (
    <main className="grid min-h-svh place-items-center p-4">
      <div className="flex w-full max-w-96 flex-col gap-4">
        <div className="flex items-center justify-between gap-2">
          <h1 className="text-title">{title}</h1>
          <LanguageSwitcher />
        </div>
        <RequestError error={error} />
        <Button
          variant="outline"
          className="self-start"
          onClick={() => location.reload()}
        >
          {t("common.actions.reload")}
        </Button>
      </div>
    </main>
  )
}
