import { useTranslation } from "react-i18next"
import { useQueries } from "@tanstack/react-query"
import { XIcon } from "lucide-react"
import { AgentCombobox } from "@/components/agent/agent-combobox"
import { agentDetailOptions } from "@/lib/query/agent"
import { getAgentConnectionStatus } from "@/lib/agent-connection"
import { Button } from "@/components/ui/button"
import { ResourceStatusBadge } from "@/components/base/status-badge"
import { RequestError } from "@/components/base/request-error"
import { useState } from "react"
import { EntityCombobox } from "@/components/base/entity-combobox"
import type { AgentInfo } from "@/lib/pb/types_agent"

export function WorkerNodePicker({
  selected,
  onChange,
  disabled,
  options,
}: {
  selected: string[]
  onChange: (ids: string[]) => void
  disabled?: boolean
  options?: AgentInfo[]
}) {
  const { t } = useTranslation()
  const [keyword, setKeyword] = useState("")
  const nodeOptions = (options ?? []).map((node) => ({
    id: node.agentId,
    label: node.name,
    disabled: !node.connection?.online,
    // 不可选的节点说明原因，可选的节点显示连接状态。
    description: t(
      node.connection?.online
        ? getAgentConnectionStatus(node).labelKey
        : "worker.offlineAction"
    ),
  }))
  const records = useQueries({
    queries: selected.map((id) => ({ ...agentDetailOptions(id) })),
  })
  return (
    <div className="flex min-w-0 flex-col gap-3">
      {options ? (
        <EntityCombobox
          multiple
          value={selected}
          onChange={onChange}
          label={t("worker.selectNodes")}
          placeholder={t("worker.selectNodes")}
          options={nodeOptions.filter((node) =>
            node.label.toLowerCase().includes(keyword.toLowerCase())
          )}
          selectedOptions={nodeOptions.filter((node) =>
            selected.includes(node.id)
          )}
          disabled={disabled}
          loading={false}
          error={undefined}
          hasMore={false}
          onSearch={setKeyword}
          onOpenChange={() => {}}
          onMore={() => {}}
          onRetry={() => {}}
        />
      ) : (
        <AgentCombobox
          multiple
          value={selected}
          onChange={onChange}
          disabled={disabled}
        />
      )}
      {selected.length > 0 && (
        <ul
          aria-label={t("worker.selectedNodes")}
          className="flex min-w-0 flex-col divide-y border text-table"
        >
          {selected.map((id, index) => {
            const record = records[index]
            const node = record.data?.agent
            return (
              <li
                key={id}
                className="flex min-w-0 flex-wrap items-center gap-2 px-3 py-2"
              >
                <span className="min-w-0 flex-1 wrap-anywhere">
                  {node?.name ?? id}
                </span>
                <ResourceStatusBadge
                  status={getAgentConnectionStatus(
                    record.error ? undefined : node
                  )}
                />
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t("worker.removeNode", {
                    name: node?.name ?? id,
                  })}
                  disabled={disabled}
                  onClick={() =>
                    onChange(selected.filter((next) => next !== id))
                  }
                >
                  <XIcon />
                </Button>
                {record.error && (
                  <div className="w-full">
                    <RequestError
                      error={record.error}
                      onRetry={() => void record.refetch()}
                    />
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}
