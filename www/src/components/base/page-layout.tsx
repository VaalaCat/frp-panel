import {
  createContext,
  useContext,
  useLayoutEffect,
  useState,
  type ReactNode,
} from "react"
import { createPortal } from "react-dom"
import type { LucideIcon } from "lucide-react"
import { useTranslation } from "react-i18next"
import { Link, useLocation, useOutletContext } from "react-router"
import type { ReturnTarget } from "@/lib/return-path"

export type PageNavigation = {
  locationKey: string
  title: string
  parent?: { label: string; to?: string }
  parents?: { label: string; to?: string }[]
}

const PageActionsTargetContext = createContext<HTMLDivElement | null>(null)

// 编辑区保留草稿和提交逻辑，只把操作按钮放到共用页头。
export function PageActions({ children }: { children: ReactNode }) {
  const target = useContext(PageActionsTargetContext)
  return target ? createPortal(children, target) : null
}

export function PageLayout({
  title,
  icon: Icon,
  titleExtra,
  parent,
  parents,
  back,
  description,
  actions,
  toolbar,
  toolbarActions,
  children,
  footer,
}: {
  title: string
  icon?: LucideIcon
  titleExtra?: ReactNode
  parent?: PageNavigation["parent"]
  parents?: PageNavigation["parents"]
  back?: ReturnTarget
  description?: ReactNode
  actions?: ReactNode
  toolbar?: ReactNode
  toolbarActions?: ReactNode
  children: ReactNode
  footer?: ReactNode
}) {
  const { t } = useTranslation()
  const { key } = useLocation()
  const [actionsTarget, setActionsTarget] = useState<HTMLDivElement | null>(
    null
  )
  const setNavigation = useOutletContext<
    ((navigation: PageNavigation) => void) | null
  >()
  // 页面没给 parent 和 parents 时，面包屑父级与页内返回链接是同一个来源。
  const crumb =
    parent ??
    (!parents && back ? { label: t(back.crumbKey), to: back.to } : undefined)
  const parentLabel = crumb?.label
  const parentPath = crumb?.to
  const parentsKey = JSON.stringify(parents)
  useLayoutEffect(() => {
    setNavigation?.({
      locationKey: key,
      title,
      parents: parentsKey ? JSON.parse(parentsKey) : undefined,
      parent: parentLabel ? { label: parentLabel, to: parentPath } : undefined,
    })
  }, [key, title, parentLabel, parentPath, parentsKey, setNavigation])
  return (
    <PageActionsTargetContext.Provider value={actionsTarget}>
      <section className="flex min-w-0 flex-col gap-4">
        <header className="flex min-w-0 flex-wrap items-start justify-between gap-x-4 gap-y-2">
          <div className="flex min-h-8 min-w-0 flex-wrap items-center gap-2">
            <h1 className="flex min-w-0 items-center gap-2 text-title wrap-anywhere">
              {Icon && (
                <Icon
                  aria-hidden="true"
                  className="size-4 shrink-0 color-muted"
                />
              )}
              <span>{title}</span>
            </h1>
            {titleExtra && (
              <div className="flex flex-wrap items-center gap-2 text-table">
                {titleExtra}
              </div>
            )}
          </div>
          <div className="ml-auto flex max-w-full min-w-0 flex-wrap items-center gap-2">
            <div ref={setActionsTarget} className="contents" />
            {actions}
          </div>
          {description && (
            <div className="w-full text-ui color-muted">{description}</div>
          )}
          {back && (
            <div className="w-full text-ui color-muted">
              <Link className="text-link" to={back.to}>
                {t(back.backKey)}
              </Link>
            </div>
          )}
        </header>
        {(toolbar || toolbarActions) && (
          <div className="flex flex-wrap items-end justify-between gap-2">
            {toolbar && (
              <div className="flex min-w-0 flex-1 flex-wrap items-end gap-2">
                {toolbar}
              </div>
            )}
            {toolbarActions && (
              <div className="ml-auto flex flex-wrap items-center gap-2">
                {toolbarActions}
              </div>
            )}
          </div>
        )}
        <div className="flex min-w-0 flex-col gap-4">{children}</div>
        {footer && <footer>{footer}</footer>}
      </section>
    </PageActionsTargetContext.Provider>
  )
}
