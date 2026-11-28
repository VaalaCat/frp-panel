import { Link, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { PlusIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { PageLayout } from "@/components/base/page-layout"
import { EntityDescription } from "@/components/base/entity-description"
import { FRPServerList } from "@/components/frp/frp-server-list"
export function FRPServersPage() {
  const { t } = useTranslation()
  const location = useLocation()
  const returnTo = location.pathname + location.search
  return (
    <PageLayout
      title={t("ingress.title")}
      description={<EntityDescription entity="gateway" />}
      actions={
        <Button
          nativeButton={false}
          render={
            <Link
              to={`/frp/servers/create?returnTo=${encodeURIComponent(returnTo)}`}
            />
          }
        >
          <PlusIcon data-icon="inline-start" />
          {t("ingress.add")}
        </Button>
      }
    >
      <FRPServerList active returnTo={returnTo} />
    </PageLayout>
  )
}
