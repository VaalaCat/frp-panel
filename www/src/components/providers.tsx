import { useEffect, useState } from "react"
import {
  QueryClientProvider,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import { createQueryClient, bindQuerySession } from "@/lib/query/client"
import type { ReactNode } from "react"
import { useNavigate } from "react-router"
import { useTranslation } from "react-i18next"
import { LanguageSwitcher } from "@/components/language-switcher"
import { Spinner } from "@/components/ui/spinner"
import { Button } from "@/components/ui/button"
import { ApiError } from "@/lib/api/request"
import { restoreSession } from "@/lib/api/auth"
import { RequestError } from "@/components/base/request-error"
import { AppToaster } from "@/components/base/app-toaster"

export function Providers({ children }: { children: ReactNode }) {
  const [client] = useState(createQueryClient)
  useEffect(() => bindQuerySession(client), [client])
  return (
    <QueryClientProvider client={client}>
      <SessionRestore>{children}</SessionRestore>
      <AppToaster />
    </QueryClientProvider>
  )
}

function SessionRestore({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const client = useQueryClient()
  useEffect(() => {
    document.title = "FRP Panel"
  }, [])
  const restore = useQuery({
    queryKey: ["session", "restore"],
    queryFn: async ({ signal }) => {
      try {
        await restoreSession({ signal })
      } catch (error) {
        if (!(error instanceof ApiError && error.kind === "unauthorized"))
          throw error
      }
      return true
    },
    staleTime: Infinity,
    refetchOnMount: false,
    refetchOnReconnect: false,
  })
  const retry = () => {
    void restore.refetch()
  }
  if (!restore.isSuccess)
    return (
      <main className="grid min-h-svh place-items-center p-4">
        <div className="flex w-full max-w-96 flex-col gap-4">
          <div className="flex items-center justify-between gap-2">
            <h1 className="text-title">FRP Panel</h1>
            <LanguageSwitcher />
          </div>
          {restore.isPending || restore.isFetching ? (
            <p role="status" className="text-ui color-muted">
              <Spinner aria-label={t("auth.restoring")} /> {t("auth.restoring")}
            </p>
          ) : (
            <>
              <RequestError error={restore.error} onRetry={retry} />
              <Button
                variant="ghost"
                onClick={() => {
                  client.setQueryData(["session", "restore"], true)
                  navigate("/login", { replace: true })
                }}
              >
                {t("auth.login.go")}
              </Button>
            </>
          )}
        </div>
      </main>
    )
  return children
}
