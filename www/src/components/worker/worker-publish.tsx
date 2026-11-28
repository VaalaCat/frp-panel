import { useSearchParams } from "react-router"
import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import { useQuery } from "@tanstack/react-query"
import { $session } from "@/lib/api/session"
import { workerDetailOptions } from "@/lib/query/worker"
import { getReturnTarget } from "@/lib/return-path"
import { PageLayout } from "@/components/base/page-layout"
import { RequestError } from "@/components/base/request-error"
import { Skeleton } from "@/components/ui/skeleton"
import { ServiceCreate } from "@/components/service/service-create"

export function WorkerPublish() {
  const { user } = useStore($session)
  const [params] = useSearchParams()
  const id = params.get("id") ?? ""
  return (
    <WorkerPublishLoader
      key={`${user?.tenantID}:${user?.userID}:${id}`}
      id={id}
    />
  )
}

function WorkerPublishLoader({ id }: { id: string }) {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const detail = useQuery({ ...workerDetailOptions(id), enabled: !!id })
  return detail.data ? (
    <ServiceCreate worker={detail.data} />
  ) : (
    <PageLayout
      title={t("worker.publishTitle")}
      back={getReturnTarget(params.get("returnTo"), "/workers")}
    >
      {!id ? (
        <p className="text-ui">{t("worker.missingId")}</p>
      ) : detail.error ? (
        <RequestError
          error={detail.error}
          onRetry={() => void detail.refetch()}
        />
      ) : (
        <Skeleton className="h-28 w-full" />
      )}
    </PageLayout>
  )
}
