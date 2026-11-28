import type { ReactNode } from "react"
import type { TFunction } from "i18next"
import { notifySuccess } from "@/lib/notify"

// 删除服务确认弹窗的说明；会一起回收连接器时另起一行说明
export function serviceDeleteDescription(
  t: TFunction,
  reclaimedConnector: string | undefined
): ReactNode {
  return (
    <>
      {t("service.deleteHint")}
      {reclaimedConnector && (
        <span className="block">
          {t("service.deleteReclaimHint", { name: reclaimedConnector })}
        </span>
      )}
    </>
  )
}

// 删除响应是否说明所属连接器被一起回收
export function isConnectorReclaimed(response: object): boolean {
  return "clientReclaimed" in response && response.clientReclaimed === true
}

// 删除服务成功后的提示；删除响应说明连接器被一起回收时，提示回收了哪个
export function notifyServiceDeleted(
  t: TFunction,
  response: object,
  deleted: { name: string; connector: string }
): void {
  notifySuccess(
    isConnectorReclaimed(response)
      ? t("service.deletedWithConnector", {
          name: deleted.name,
          connector: deleted.connector,
        })
      : t("edit.deleted", { name: deleted.name })
  )
}
