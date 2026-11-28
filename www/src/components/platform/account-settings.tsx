import { useEffect, useRef, useState, type FormEvent } from "react"
import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import { $session, isSessionCurrent, setSessionUser } from "@/lib/api/session"
import { getUserInfo, updateUserInfo } from "@/lib/api/user"
import { ApiError } from "@/lib/api/request"
import { UpdateUserInfoRequest } from "@/lib/pb/api_user"
import type { User } from "@/lib/pb/common"
import { PageActions, PageLayout } from "@/components/base/page-layout"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import {
  InformationField,
  InformationFields,
} from "@/components/base/basic-information"
import { FormInput } from "@/components/base/form-input"
import { RequestError } from "@/components/base/request-error"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { Button } from "@/components/ui/button"
import { FieldError } from "@/components/ui/field"
import { Spinner } from "@/components/ui/spinner"

function readAccountDraft(user: User) {
  return {
    userName: user.userName || "",
    email: user.email || "",
    currentPassword: "",
    password: "",
    passwordConfirmation: "",
  }
}

const accountFieldLabels = {
  userName: "accountSettings.userName",
  email: "accountSettings.email",
  currentPassword: "accountSettings.currentPassword",
  password: "accountSettings.password",
  passwordConfirmation: "accountSettings.passwordConfirmation",
} as const satisfies Record<keyof ReturnType<typeof readAccountDraft>, string>

export function AccountSettings() {
  const { t } = useTranslation()
  const session = useStore($session)
  const [identity, setIdentity] = useState({ user: session.user, revision: 0 })
  const [savedUser, setSavedUser] = useState<User>()
  // 新身份建立独立草稿，旧请求不能继续修改新登录账号的页面。
  if (identity.user !== session.user)
    setIdentity({ user: session.user, revision: identity.revision + 1 })
  return (
    <PageLayout
      title={t("accountSettings.title")}
      parent={{ label: t("navigation.settings") }}
    >
      {session.user && (
        <AccountSettingsForm
          key={identity.revision}
          user={session.user}
          onSaved={setSavedUser}
        />
      )}
      {savedUser && savedUser === session.user && (
        <p role="status" className="text-ui color-muted">
          {t("accountSettings.saved")}
        </p>
      )}
    </PageLayout>
  )
}

function AccountSettingsForm({
  user,
  onSaved,
}: {
  user: User
  onSaved(user: User): void
}) {
  const { t } = useTranslation()
  const [origin] = useState(() => $session.get())
  const [draft, setDraft] = useState(() => readAccountDraft(user))
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<unknown>()
  const [validation, setValidation] = useState<
    Partial<Record<keyof typeof draft, string>>
  >({})
  const submission = useRef<AbortController | undefined>(undefined)
  useEffect(() => () => submission.current?.abort(), [])
  const dirty = JSON.stringify(draft) !== JSON.stringify(readAccountDraft(user))
  const disabled = pending || !isSessionCurrent(origin)
  const customValidation = {
    userName:
      draft.userName.trim().length < 2
        ? t("accountSettings.validation.userName")
        : "",
    email: "",
    currentPassword:
      draft.password && !draft.currentPassword
        ? t("accountSettings.validation.currentPassword")
        : "",
    password:
      draft.password && draft.password.length < 6
        ? t("accountSettings.validation.password")
        : "",
    passwordConfirmation:
      draft.password !== draft.passwordConfirmation
        ? t("accountSettings.validation.passwordConfirmation")
        : "",
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (disabled || !dirty || submission.current || !isSessionCurrent(origin))
      return
    const controller = new AbortController()
    submission.current = controller
    setPending(true)
    setError(undefined)
    try {
      await updateUserInfo(
        UpdateUserInfoRequest.create({
          userInfo: {
            userName: draft.userName.trim(),
            email: draft.email.trim(),
            ...(draft.password ? { rawPassword: draft.password } : {}),
          },
          ...(draft.password ? { currentPassword: draft.currentPassword } : {}),
        }),
        { signal: controller.signal }
      )
      if (!isSessionCurrent(origin) || controller.signal.aborted) return
      const response = await getUserInfo({ signal: controller.signal })
      if (!isSessionCurrent(origin) || controller.signal.aborted) return
      if (!response.userInfo)
        throw new ApiError("Missing user information", {
          kind: "decode",
          localMessage: { key: "common.errors.missingUser" },
        })
      onSaved(response.userInfo)
      setSessionUser(response.userInfo)
    } catch (failure) {
      if (isSessionCurrent(origin) && !controller.signal.aborted)
        setError(failure)
    } finally {
      submission.current = undefined
      if (isSessionCurrent(origin) && !controller.signal.aborted)
        setPending(false)
    }
  }

  function renderAccountField(name: keyof typeof draft) {
    const message = validation[name]
    return (
      <div className="flex min-w-0 flex-col gap-1.5">
        <FormInput
          id={`account-${name}`}
          name={name}
          label={t(accountFieldLabels[name])}
          type={
            name === "email"
              ? "email"
              : name === "userName"
                ? "text"
                : "password"
          }
          autoComplete={
            name === "userName"
              ? "username"
              : name === "email"
                ? "email"
                : name === "currentPassword"
                  ? "current-password"
                  : "new-password"
          }
          value={draft[name]}
          required={name === "userName" || name === "email"}
          disabled={disabled}
          description={
            name === "password" ? t("accountSettings.passwordHint") : undefined
          }
          aria-invalid={!!message}
          aria-describedby={message ? `account-${name}-error` : undefined}
          ref={(input) => {
            input?.setCustomValidity(customValidation[name])
          }}
          onInvalid={(event) => {
            event.preventDefault()
            const message = event.currentTarget.validationMessage
            setValidation((previous) => ({ ...previous, [name]: message }))
          }}
          onChange={(event) => {
            setDraft({ ...draft, [name]: event.target.value })
            setValidation((previous) => ({
              ...previous,
              [name]: undefined,
              ...(name === "password"
                ? {
                    currentPassword: undefined,
                    passwordConfirmation: undefined,
                  }
                : {}),
            }))
          }}
        />
        {message && (
          <FieldError id={`account-${name}-error`} className="text-ui">
            {message}
          </FieldError>
        )}
      </div>
    )
  }

  return (
    <>
      <UnsavedChangesGuard dirty={dirty} enabled={isSessionCurrent(origin)} />
      <PageActions>
        <Button
          type="button"
          variant="outline"
          disabled={disabled || !dirty}
          onClick={() => {
            setDraft(readAccountDraft(user))
            setValidation({})
            setError(undefined)
          }}
        >
          {t("ingress.revert")}
        </Button>
        <Button
          type="submit"
          form="account-settings"
          disabled={disabled || !dirty}
        >
          {pending && <Spinner aria-label={t("common.loading")} />}
          {t("ingress.apply")}
        </Button>
      </PageActions>
      <form
        id="account-settings"
        className="flex min-w-0 flex-col gap-4"
        onSubmit={(event) => {
          void submit(event)
        }}
      >
        <ConfigurationLayout title={t("accountSettings.profile")}>
          <div className="grid items-start gap-3 sm:grid-cols-2">
            {renderAccountField("userName")}
            {renderAccountField("email")}
          </div>
        </ConfigurationLayout>
        <ConfigurationLayout title={t("accountSettings.changePassword")}>
          <div className="flex min-w-0 flex-col gap-3">
            <div className="grid items-start gap-3 sm:grid-cols-2">
              {renderAccountField("currentPassword")}
            </div>
            <div className="grid items-start gap-3 sm:grid-cols-2">
              {renderAccountField("password")}
              {renderAccountField("passwordConfirmation")}
            </div>
          </div>
        </ConfigurationLayout>
        <ConfigurationLayout title={t("accountSettings.identity")}>
          <InformationFields>
            <InformationField label={t("accountSettings.userID")}>
              {user.userID?.toString() || "—"}
            </InformationField>
            <InformationField label={t("accountSettings.tenantID")}>
              {user.tenantID?.toString() || "—"}
            </InformationField>
            <InformationField label={t("accountSettings.role")}>
              {user.role || "—"}
            </InformationField>
          </InformationFields>
        </ConfigurationLayout>
        {!!error && <RequestError error={error} />}
      </form>
    </>
  )
}
