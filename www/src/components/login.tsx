import { useEffect, useRef, useState } from "react"
import type { FormEvent } from "react"
import { Link, useLocation, useNavigate, useSearchParams } from "react-router"
import { useTranslation } from "react-i18next"
import { Spinner } from "@/components/ui/spinner"
import { Button } from "@/components/ui/button"
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { useMutation } from "@tanstack/react-query"
import { loginOptions } from "@/lib/query/auth"
import { ApiError } from "@/lib/api/request"
import { RequestError } from "@/components/base/request-error"
import { getReturnPath } from "@/lib/return-path"

export function LoginComponent() {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const navigate = useNavigate()
  const location = useLocation()
  const returnTo = getReturnPath(params.get("returnTo"))
  const mutation = useMutation(loginOptions)
  const pending = mutation.isPending
  const [logoutError, setLogoutError] = useState<unknown>(() => {
    const failure = location.state?.logoutError
    if (!failure) return undefined
    return failure.kind
      ? new ApiError(failure.message, failure, failure.cause)
      : new Error(failure.message, { cause: failure.cause })
  })
  const request = useRef<AbortController | null>(null)
  useEffect(() => () => request.current?.abort(), [])
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (request.current) return
    const form = new FormData(event.currentTarget)
    const controller = new AbortController()
    request.current = controller
    setLogoutError(undefined)
    try {
      await mutation.mutateAsync({
        credentials: {
          username: String(form.get("username")),
          password: String(form.get("password")),
        },
        signal: controller.signal,
      })
      if (!controller.signal.aborted) navigate(returnTo, { replace: true })
    } catch {
      // Mutation 保存请求诊断；取消后不发布身份。
    } finally {
      if (!controller.signal.aborted) {
        request.current = null
      }
    }
  }
  const error = mutation.error ?? logoutError
  return (
    <form onSubmit={submit} aria-busy={pending} className="flex flex-col gap-4">
      <FieldGroup className="gap-4">
        <Field data-disabled={pending}>
          <FieldLabel className="text-ui" htmlFor="username">
            {t("auth.username")}
          </FieldLabel>
          <Input
            id="username"
            name="username"
            autoComplete="username"
            required
            disabled={pending}
            autoFocus
          />
        </Field>
        <Field data-disabled={pending}>
          <FieldLabel className="text-ui" htmlFor="password">
            {t("auth.password")}
          </FieldLabel>
          <Input
            id="password"
            name="password"
            type="password"
            autoComplete="current-password"
            required
            disabled={pending}
          />
        </Field>
      </FieldGroup>
      {error != null && <RequestError error={error} />}
      <Button type="submit" disabled={pending}>
        {pending && (
          <Spinner
            data-icon="inline-start"
            aria-label={t("auth.login.pending")}
          />
        )}
        {t(pending ? "auth.login.pending" : "auth.login.action")}
      </Button>
      <p className="text-ui color-muted">
        {t("auth.login.noAccount")}
        <Button
          variant="link"
          nativeButton={false}
          render={
            <Link to={`/register?returnTo=${encodeURIComponent(returnTo)}`} />
          }
        >
          {t("auth.register.action")}
        </Button>
      </p>
    </form>
  )
}
