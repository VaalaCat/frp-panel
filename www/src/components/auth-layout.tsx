import type { ReactNode } from "react"
import { useEffect } from "react"
import { BrandLogo } from "@/components/brand-logo"
import { LanguageSwitcher } from "@/components/language-switcher"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"

export function AuthLayout({
  title,
  description,
  children,
}: {
  title: string
  description: string
  children: ReactNode
}) {
  useEffect(() => {
    document.title = title + " · FRP Panel"
  }, [title])
  return (
    <main className="grid min-h-svh place-items-center p-4">
      <Card className="w-full max-w-96">
        <CardHeader>
          <div className="flex items-start justify-between gap-2">
            <CardTitle className="text-title">
              <h1 className="flex items-center gap-2 text-title">
                <BrandLogo className="size-6" />
                {title}
              </h1>
            </CardTitle>
            <LanguageSwitcher />
          </div>
          <CardDescription className="text-ui">{description}</CardDescription>
        </CardHeader>
        <CardContent className="text-body">{children}</CardContent>
      </Card>
    </main>
  )
}
