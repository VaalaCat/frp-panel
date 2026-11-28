import { useEffect, useRef, useState } from "react"
import type { FormEvent } from "react"
import { Link, useNavigate, useSearchParams } from "react-router"
import { useTranslation } from "react-i18next"
import { Spinner } from "@/components/ui/spinner"
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { useMutation } from "@tanstack/react-query"
import { loginOptions, registerOptions } from "@/lib/query/auth"
import { RequestError } from "@/components/base/request-error"
import { getReturnPath } from "@/lib/return-path"

export function RegisterComponent() {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const returnTo = getReturnPath(params.get("returnTo"))
  const navigate = useNavigate()
  const registration = useMutation(registerOptions)
  const signIn = useMutation(loginOptions)
  const pending = registration.isPending || signIn.isPending
  const created = registration.isSuccess
  const [mismatch, setMismatch] = useState(false)
  const error = registration.error ?? signIn.error
  const request = useRef<AbortController | null>(null)
  useEffect(() => () => request.current?.abort(), [])
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (request.current || created) return
    const form = new FormData(event.currentTarget)
    const password = String(form.get("password"))
    if (password !== form.get("confirmPassword")) {
      setMismatch(true)
      return
    }
    const credentials = { username: String(form.get("username")), password }
    const controller = new AbortController()
    request.current = controller
    setMismatch(false)
    try {
      await registration.mutateAsync({
        credentials: { ...credentials, email: String(form.get("email")) },
        signal: controller.signal,
      })
      if (controller.signal.aborted) return
      await signIn.mutateAsync({ credentials, signal: controller.signal })
      if (!controller.signal.aborted) navigate(returnTo, { replace: true })
    } catch {
      // 注册成功和自动登录失败分别由两个 Mutation 表达。
    } finally {
      if (!controller.signal.aborted) {
        request.current = null
      }
    }
  }
  return created ? (
    <div className="flex flex-col gap-4">
      <h2 className="text-section">{t("auth.register.created")}</h2>
      <p className="text-ui color-muted">
        {t("auth.register.createdDescription")}
      </p>
      {pending ? (
        <p role="status" className="text-ui color-muted">
          <Spinner
            data-icon="inline-start"
            aria-label={t("auth.login.pending")}
          />{" "}
          {t("auth.login.pending")}
        </p>
      ) : (
        error != null && <RequestError error={error} />
      )}
      {!pending && (
        <Button
          nativeButton={false}
          render={
            <Link to={`/login?returnTo=${encodeURIComponent(returnTo)}`} />
          }
        >
          {t("auth.login.go")}
        </Button>
      )}
    </div>
  ) : (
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
          <FieldLabel className="text-ui" htmlFor="email">
            {t("auth.email")}
          </FieldLabel>
          <Input
            id="email"
            name="email"
            type="email"
            autoComplete="email"
            required
            disabled={pending}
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
            autoComplete="new-password"
            required
            disabled={pending}
            onChange={() => setMismatch(false)}
          />
        </Field>
        <Field data-invalid={mismatch} data-disabled={pending}>
          <FieldLabel className="text-ui" htmlFor="confirm-password">
            {t("auth.confirmPassword")}
          </FieldLabel>
          <Input
            id="confirm-password"
            name="confirmPassword"
            type="password"
            autoComplete="new-password"
            required
            disabled={pending}
            aria-invalid={mismatch}
            aria-describedby={mismatch ? "password-error" : undefined}
            onChange={() => setMismatch(false)}
          />
          {mismatch && (
            <FieldError className="text-ui" id="password-error">
              {t("auth.passwordMismatch")}
            </FieldError>
          )}
        </Field>
      </FieldGroup>
      {error != null && <RequestError error={error} />}
      <Button type="submit" disabled={pending}>
        {pending && (
          <Spinner
            data-icon="inline-start"
            aria-label={t("auth.register.pending")}
          />
        )}
        {t(pending ? "auth.register.pending" : "auth.register.action")}
      </Button>
      <p className="text-ui color-muted">
        {t("auth.register.hasAccount")}
        <Button
          variant="link"
          nativeButton={false}
          render={
            <Link to={`/login?returnTo=${encodeURIComponent(returnTo)}`} />
          }
        >
          {t("auth.login.action")}
        </Button>
      </p>
    </form>
  )
}
