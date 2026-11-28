import type { ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { CopyButton } from "./copy-button"
import { Button } from "@/components/ui/button"
import { updateOverflowTitle } from "@/lib/utils"
import {
  Popover,
  PopoverTrigger,
  PopoverContent,
} from "@/components/ui/popover"

export function AddressLinks({
  addresses,
  children,
}: {
  addresses: readonly { text: string; url?: string }[]
  children?: ReactNode
}) {
  const { t } = useTranslation()
  if (!addresses.length) return <span>—</span>
  const first = addresses[0]
  const link = (address: typeof first, compact = false) =>
    address.url ? (
      <a
        href={address.url}
        target="_blank"
        rel="noreferrer"
        className={compact ? "block max-w-64 truncate text-link" : "text-link"}
        onMouseEnter={compact ? updateOverflowTitle : undefined}
        onFocus={compact ? updateOverflowTitle : undefined}
      >
        {address.text}
      </a>
    ) : (
      <span
        tabIndex={compact ? 0 : undefined}
        className={compact ? "block max-w-64 truncate" : undefined}
        onMouseEnter={compact ? updateOverflowTitle : undefined}
        onFocus={compact ? updateOverflowTitle : undefined}
      >
        {address.text}
      </span>
    )
  return (
    <div className="flex items-center gap-1 whitespace-nowrap">
      {children ?? link(first, true)}
      <CopyButton value={first.text} />
      {addresses.length > 1 && (
        <Popover>
          <PopoverTrigger
            render={
              <Button
                variant="ghost"
                size="sm"
                aria-label={t("configuration.itemCount", {
                  count: addresses.length,
                })}
              />
            }
          >
            +{addresses.length - 1}
          </PopoverTrigger>
          <PopoverContent
            className="w-auto max-w-[calc(100vw-2rem)] p-3"
            align="start"
          >
            <div className="flex max-h-72 flex-col gap-2 overflow-auto p-1 text-table">
              {addresses.map((address) => (
                <div
                  key={address.text}
                  className="flex items-center justify-between gap-2 whitespace-nowrap"
                >
                  {link(address)}
                  <CopyButton value={address.text} />
                </div>
              ))}
            </div>
          </PopoverContent>
        </Popover>
      )}
    </div>
  )
}
