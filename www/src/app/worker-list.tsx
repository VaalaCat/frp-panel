import { Link, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { PlusIcon } from "lucide-react"
import { PageLayout } from "@/components/base/page-layout"
import { EntityDescription } from "@/components/base/entity-description"
import { Button } from "@/components/ui/button"
import { WorkerList } from "@/components/worker/worker-list"
export function WorkersPage() {
  const { t } = useTranslation()
  const location = useLocation()
  return (
    <PageLayout
      title={t("worker.title")}
      description={<EntityDescription entity="worker" />}
      actions={
        <Button
          nativeButton={false}
          render={
            <Link
              to={`/workers/create?returnTo=${encodeURIComponent(location.pathname + location.search)}`}
            />
          }
        >
          <PlusIcon data-icon="inline-start" />
          {t("worker.create")}
        </Button>
      }
    >
      <WorkerList />
    </PageLayout>
  )
}
