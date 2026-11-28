import type { TFunction } from "i18next"

// 详情页因刷新失败或别的页签有未提交的修改而不允许操作时，给设置页签 DangerZone 的禁用原因；
// 刷新失败优先：先重试，否则应用修改也会被拒绝
export function getBlockedReason(
  t: TFunction,
  { error, dirty }: { error: unknown; dirty: boolean }
): string | undefined {
  if (error) return t("edit.refreshFailedBlocked")
  return dirty ? t("ingress.dirtyActions") : undefined
}
