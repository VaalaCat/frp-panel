import type { ReactNode } from "react"
import {
  Layout,
  I18nLabelDefaults,
  type Model,
  type TabNode,
} from "flexlayout-react"
import { useTranslation } from "react-i18next"
import {
  ArrowDownIcon,
  ArrowLeftIcon,
  ArrowRightIcon,
  ArrowUpIcon,
  MaximizeIcon,
  MinimizeIcon,
  PanelsTopLeftIcon,
  PlusIcon,
  XIcon,
} from "lucide-react"
import { entityIcons } from "@/lib/entity-icons"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import "flexlayout-react/style/light.css"
import "./debug-workspace.css"

export type SplitDirection = "LEFT" | "RIGHT" | "TOP" | "BOTTOM"
export function DebugDockLayout({
  model,
  factory,
  onChange,
  onNew,
  onSplit,
  onExitFullscreen,
}: {
  model: Model
  factory: (node: TabNode) => ReactNode
  onChange: () => void
  onNew: (groupId: string) => void
  onSplit: (groupId: string, direction: SplitDirection) => void
  onExitFullscreen?: () => void
}) {
  const { t } = useTranslation()
  const labels: Record<string, string> = {
    "flexlayout.ui.close.tab": t("debug.closeTab"),
    "flexlayout.ui.maximize.tabset": t("debug.maximizeArea"),
    "flexlayout.ui.restore.tabset": t("debug.restoreArea"),
    "flexlayout.ui.overflow.menu.tooltip": t("debug.hiddenTabs"),
  }
  return (
    <Layout
      model={model}
      factory={factory}
      onModelChange={onChange}
      realtimeResize
      i18nTranslator={(key) =>
        labels[key] ?? (I18nLabelDefaults as Record<string, string>)[key] ?? key
      }
      onRenderTab={(node, values) => {
        // 只缩短正文，读屏和溢出菜单的无障碍名称保留完整说明。
        values.content = node.getConfig()?.label ?? values.content
        values.leading =
          node.getComponent() === "logs" ? (
            <entityIcons.logs className="size-3.5" />
          ) : node.getComponent() === "empty" ? (
            <PlusIcon className="size-3.5" />
          ) : (
            <entityIcons.terminal className="size-3.5" />
          )
      }}
      onRenderTabSet={(node, values) => {
        values.stickyButtons.push(
          <Button
            key="new"
            variant="ghost"
            size="icon"
            className="flexlayout__tab_toolbar_button text-ui"
            aria-label={t("debug.newInArea")}
            onClick={() => onNew(node.getId())}
          >
            <PlusIcon />
          </Button>
        )
        values.buttons.push(
          <DropdownMenu key="split">
            <DropdownMenuTrigger
              render={
                <Button
                  variant="ghost"
                  size="icon"
                  className="flexlayout__tab_toolbar_button text-ui"
                  aria-label={t("debug.splitArea")}
                />
              }
            >
              <PanelsTopLeftIcon />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuGroup>
                {(
                  [
                    ["LEFT", ArrowLeftIcon],
                    ["RIGHT", ArrowRightIcon],
                    ["TOP", ArrowUpIcon],
                    ["BOTTOM", ArrowDownIcon],
                  ] as const
                ).map(([direction, Icon]) => (
                  <DropdownMenuItem
                    key={direction}
                    onClick={() => onSplit(node.getId(), direction)}
                  >
                    <Icon />
                    {t(`debug.split.${direction}`)}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuGroup>
            </DropdownMenuContent>
          </DropdownMenu>
        )
        if (onExitFullscreen)
          values.buttons.push(
            <Button
              key="exit-fullscreen"
              variant="ghost"
              size="icon"
              className="flexlayout__tab_toolbar_button text-ui"
              aria-label={t("debug.exitFullscreen")}
              title={t("debug.exitFullscreen")}
              onClick={onExitFullscreen}
            >
              <MinimizeIcon />
            </Button>
          )
      }}
      icons={{
        close: <XIcon className="size-3.5" />,
        maximize: <MaximizeIcon className="size-3.5" />,
        restore: <MinimizeIcon className="size-3.5" />,
      }}
      onTabSetPlaceHolder={(node) => (
        <div className="flex size-full flex-col items-center justify-center gap-3 p-4 text-center">
          <p className="text-ui color-muted">{t("debug.empty")}</p>
          <Button onClick={() => onNew(node.getId())}>
            <PlusIcon data-icon="inline-start" />
            {t("debug.newSession")}
          </Button>
        </div>
      )}
    />
  )
}
