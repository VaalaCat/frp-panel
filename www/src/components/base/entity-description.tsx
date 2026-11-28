import { useId, useState, type ReactNode } from "react"
import { Trans, useTranslation } from "react-i18next"
import {
  Popover,
  PopoverContent,
  PopoverDescription,
  PopoverTitle,
  PopoverTrigger,
} from "@/components/ui/popover"

type Entity =
  | "node"
  | "gateway"
  | "connector"
  | "service"
  | "visitor"
  | "network"
  | "interface"
  | "connection"
  | "worker"

function EntityTerm({
  entity,
  children,
}: {
  entity: Entity
  children?: ReactNode
}) {
  const { t } = useTranslation()
  const triggerId = useId()
  const [open, setOpen] = useState(false)
  return (
    <Popover open={open} onOpenChange={setOpen} triggerId={triggerId}>
      <PopoverTrigger
        id={triggerId}
        openOnHover
        className="inline cursor-help text-help text-inherit outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring"
        onFocus={(event) => {
          if (event.currentTarget.matches(":focus-visible")) setOpen(true)
        }}
      >
        {children}
      </PopoverTrigger>
      <PopoverContent
        initialFocus={false}
        finalFocus={false}
        className="max-w-[calc(100vw-2rem)]"
      >
        <PopoverTitle className="sr-only text-section">
          {t(`entities.${entity}.name`)}
        </PopoverTitle>
        <PopoverDescription className="text-ui">
          {t(`entities.${entity}.explanation`)}
        </PopoverDescription>
      </PopoverContent>
    </Popover>
  )
}

export function EntityDescription({ entity }: { entity: Entity }) {
  return (
    <p className="text-ui color-muted">
      <Trans
        i18nKey={`entities.${entity}.description`}
        components={{
          node: <EntityTerm entity="node" />,
          gateway: <EntityTerm entity="gateway" />,
          connector: <EntityTerm entity="connector" />,
          service: <EntityTerm entity="service" />,
          visitor: <EntityTerm entity="visitor" />,
          network: <EntityTerm entity="network" />,
          interface: <EntityTerm entity="interface" />,
          connection: <EntityTerm entity="connection" />,
          worker: <EntityTerm entity="worker" />,
          code: <code />,
        }}
      />
    </p>
  )
}
