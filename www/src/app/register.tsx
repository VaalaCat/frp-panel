import { useTranslation } from "react-i18next"
import { AuthLayout } from "@/components/auth-layout"
import { RegisterComponent } from "@/components/register"

export function RegisterPage() {
  const { t } = useTranslation()
  return (
    <AuthLayout
      title={t("auth.register.title")}
      description={t("auth.register.description")}
    >
      <RegisterComponent />
    </AuthLayout>
  )
}
