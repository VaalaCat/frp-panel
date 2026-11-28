import { Link, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { PlusIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { PageLayout } from "@/components/base/page-layout"
import { EntityDescription } from "@/components/base/entity-description"
import { FRPClientList } from "@/components/frp/frp-client-list"

export function FRPClientsPage() {
  const { t } = useTranslation()
  const location = useLocation()
  const returnTo = location.pathname + location.search
  return (
    <PageLayout
      title={t("connector.title")}
      description={<EntityDescription entity="connector" />}
      actions={
        <Button
          nativeButton={false}
          render={
            <Link
              to={`/frp/clients/create?returnTo=${encodeURIComponent(returnTo)}`}
            />
          }
        >
          <PlusIcon data-icon="inline-start" />
          {t("connector.create")}
        </Button>
      }
    >
      <FRPClientList />
    </PageLayout>
  )
}
