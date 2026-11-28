import { Link, useLocation } from "react-router"
import { useQuery } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { workerDetailOptions } from "@/lib/query/worker"
export function WorkerTarget({ id }: { id: string }) {
  const { t } = useTranslation()
  const location = useLocation()
  const worker = useQuery(workerDetailOptions(id))
  return (
    <span className="text-table">
      {t("worker.publishTarget")}：
      <Link
        className="text-link"
        to={`/workers/detail?id=${encodeURIComponent(id)}&returnTo=${encodeURIComponent(location.pathname + location.search)}`}
      >
        {worker.data?.name ?? id}
      </Link>
    </span>
  )
}
