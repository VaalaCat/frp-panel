import { useRef, type ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { ArrowRightIcon } from "lucide-react"
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogCancel,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Spinner } from "@/components/ui/spinner"

export function ConfigurationChangeDialog({
  open,
  title,
  description,
  changes,
  preview,
  confirmLabel,
  pending,
  loading = false,
  blocked = false,
  destructive = false,
  onConfirm,
  onOpenChange,
}: {
  open: boolean
  title: ReactNode
  description?: ReactNode
  changes: { label: ReactNode; before: ReactNode; after: ReactNode }[]
  preview?: ReactNode
  confirmLabel: string
  destructive?: boolean
  blocked?: boolean
  pending: boolean
  // 确认按钮禁用，并显示加载；pending 时同样显示
  loading?: boolean
  onConfirm(): void
  onOpenChange(open: boolean): void
}) {
  const { t } = useTranslation()
  const cancel = useRef<HTMLButtonElement>(null)
  return (
    <AlertDialog
      open={open}
      onOpenChange={(next) => {
        if (!pending) onOpenChange(next)
      }}
    >
      <AlertDialogContent
        className="max-w-[calc(100vw-2rem)] text-body sm:max-w-2xl"
        initialFocus={cancel}
      >
        <AlertDialogHeader>
          <AlertDialogTitle className="text-section">{title}</AlertDialogTitle>
          {description && (
            <AlertDialogDescription className="text-ui wrap-anywhere">
              {description}
            </AlertDialogDescription>
          )}
        </AlertDialogHeader>
        <div className="flex max-h-[60vh] min-w-0 flex-col gap-3 overflow-auto">
          {changes.map((change, index) => (
            <div
              key={index}
              className="grid grid-cols-[minmax(5rem,auto)_1fr_auto_1fr] items-center gap-2 text-ui"
            >
              <span className="color-muted">{change.label}</span>
              <span className="min-w-0 wrap-anywhere">{change.before}</span>
              <ArrowRightIcon className="size-4" />
              <span className="min-w-0 wrap-anywhere">{change.after}</span>
            </div>
          ))}
          {preview}
        </div>
        <AlertDialogFooter className="flex-row justify-end">
          <AlertDialogCancel ref={cancel} disabled={pending}>
            {t("common.actions.cancel")}
          </AlertDialogCancel>
          <Button
            variant={destructive ? "destructive" : "default"}
            disabled={pending || loading || blocked}
            onClick={onConfirm}
          >
            {(pending || loading) && (
              <Spinner
                data-icon="inline-start"
                aria-label={t("common.loading")}
              />
            )}
            {confirmLabel}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
