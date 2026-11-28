import { Link, useLocation, useOutletContext } from "react-router"
import { Button } from "@/components/ui/button"
import { useEffect, useLayoutEffect } from "react"
import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import {
  Empty,
  EmptyHeader,
  EmptyTitle,
  EmptyDescription,
  EmptyContent,
} from "@/components/ui/empty"
import { LanguageSwitcher } from "@/components/language-switcher"
import type { PageNavigation } from "@/components/base/page-layout"
import { $session } from "@/lib/api/session"

export function NotFoundComponent() {
  const { t } = useTranslation()
  const { user } = useStore($session)
  const { key } = useLocation()
  // 登录后在 AppLayout 里，由它登记标题并写 document.title；未登录时没有 context。
  const setNavigation = useOutletContext<
    ((navigation: PageNavigation) => void) | null
  >()
  const title = t("platform.notFound.title")
  useLayoutEffect(() => {
    setNavigation?.({ locationKey: key, title })
  }, [key, title, setNavigation])
  useEffect(() => {
    if (!setNavigation) document.title = title + " · FRP Panel"
  }, [title, setNavigation])
  return (
    <section className="flex flex-col gap-4">
      {!user && (
        <div className="flex justify-end">
          <LanguageSwitcher />
        </div>
      )}
      <Empty>
        <EmptyHeader>
          <EmptyTitle className="text-title">
            <h1 className="text-title">{title}</h1>
          </EmptyTitle>
          <EmptyDescription className="text-ui">
            {t("platform.notFound.description")}
          </EmptyDescription>
        </EmptyHeader>
        <EmptyContent className="text-body">
          <Button
            nativeButton={false}
            variant="outline"
            render={<Link to="/" />}
          >
            {t("common.actions.home")}
          </Button>
        </EmptyContent>
      </Empty>
    </section>
  )
}
