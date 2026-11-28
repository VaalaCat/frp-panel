import { useBlocker, useBeforeUnload } from "react-router"
import { useTranslation } from "react-i18next"
import { getEditResourceKey } from "@/lib/edit-navigation"
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogFooter,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
export function UnsavedChangesGuard({
  dirty,
  enabled,
}: {
  dirty: boolean
  enabled: boolean
}) {
  const { t } = useTranslation()
  const blocker = useBlocker(
    ({ currentLocation, nextLocation }) =>
      enabled &&
      dirty &&
      getEditResourceKey(currentLocation) !== getEditResourceKey(nextLocation)
  )
  useBeforeUnload((event) => {
    if (enabled && dirty) {
      event.preventDefault()
      event.returnValue = ""
    }
  })
  return (
    <AlertDialog
      open={blocker.state === "blocked"}
      onOpenChange={(open) => {
        if (!open && blocker.state === "blocked") blocker.reset()
      }}
    >
      <AlertDialogContent className="text-body">
        <AlertDialogHeader>
          <AlertDialogTitle className="text-section">
            {t("edit.leaveTitle")}
          </AlertDialogTitle>
          <AlertDialogDescription className="text-ui">
            {t("edit.unsent")}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <Button
            variant="outline"
            onClick={() => blocker.state === "blocked" && blocker.reset()}
          >
            {t("edit.continue")}
          </Button>
          <Button
            onClick={() => blocker.state === "blocked" && blocker.proceed()}
          >
            {t("edit.leave")}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
