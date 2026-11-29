import { useStore } from "@nanostores/react"
import { SystemSettings } from "@/components/platform/system-settings"
import { $session } from "@/lib/api/session"

export function SystemPage() {
  const { user } = useStore($session)
  const userId = user?.userID?.toString() ?? ""
  return <SystemSettings key={userId} userId={userId} />
}
