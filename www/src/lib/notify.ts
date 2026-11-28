import { createElement } from "react"
import type { TFunction } from "i18next"
import { toast } from "sonner"
import { copyText } from "@/lib/clipboard"
import {
  ApiError,
  getRequestErrorDetail,
  getRequestErrorMessage,
} from "@/lib/api/request"

// 全站唯一调用 sonner 的地方；页面和组件只通过这里发 toast。
export function notifySuccess(message: string, description?: string): void {
  toast.success(message, { duration: 4000, description })
}

export function notifyFailure(error: unknown, t: TFunction): void {
  const detail = getRequestErrorDetail(error)
  const traceId = error instanceof ApiError ? error.traceId : undefined
  toast.error(getRequestErrorMessage(error, t), {
    duration: Infinity,
    closeButton: true,
    description: detail
      ? createElement(
          "details",
          null,
          createElement(
            "summary",
            { className: "cursor-pointer" },
            t("common.errors.detail")
          ),
          createElement("p", { className: "wrap-anywhere" }, detail)
        )
      : undefined,
    action: traceId
      ? {
          label: t("common.actions.copyTraceId"),
          onClick: (event) => {
            // 阻止 sonner 在点击后关闭，复制失败的提示才能和原错误一起留在屏幕上
            event.preventDefault()
            copyText(traceId).then(
              () => notifySuccess(t("common.copy.success")),
              // 把 Trace ID 原文放进提示，用户可以手动选中复制
              () =>
                toast.error(t("common.copy.manual"), {
                  duration: Infinity,
                  closeButton: true,
                  description: createElement(
                    "p",
                    { className: "select-all wrap-anywhere" },
                    traceId
                  ),
                })
            )
          },
        }
      : undefined,
  })
}
