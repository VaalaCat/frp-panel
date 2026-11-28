import { useTranslation } from "react-i18next"
import { AuthLayout } from "@/components/auth-layout"
import { LoginComponent } from "@/components/login"

export function LoginPage() {
  const { t } = useTranslation()
  return (
    <AuthLayout
      title={t("auth.login.title")}
      description={t("auth.login.description")}
    >
      <LoginComponent />
    </AuthLayout>
  )
}
