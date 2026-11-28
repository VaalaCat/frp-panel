import { useLayoutEffect, useRef, type ComponentProps } from "react"
import { Handle, Position } from "@xyflow/react"
import type { RuntimeLayoutNode } from "@/lib/runtime-graph-layout"
import { cn } from "@/lib/utils"

export function BaseNode({
  kind,
  draggable = false,
  height,
  inputs,
  outputs,
  selected,
  related,
  external,
  label,
  className,
  onContentHeightChange,
  onKeyDown,
  onSelect,
  children,
  ...props
}: Omit<ComponentProps<"div">, "onSelect"> & {
  draggable?: boolean
  kind: RuntimeLayoutNode["kind"]
  height: number
  inputs: readonly { id: string; side: "left" | "right"; y: number }[]
  outputs: readonly { id: string; side: "left" | "right"; y: number }[]
  selected: boolean
  related: boolean
  external?: boolean
  label?: string
  onContentHeightChange?(height: number): void
  onSelect(): void
}) {
  const content = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    if (!onContentHeightChange) return
    const observer = new ResizeObserver(([entry]) =>
      onContentHeightChange(Math.ceil(entry.contentRect.height))
    )
    observer.observe(content.current!)
    return () => observer.disconnect()
  }, [onContentHeightChange])
  return (
    <div
      data-slot="base-node"
      data-node-kind={kind}
      data-selected={selected || undefined}
      data-related={related || undefined}
      tabIndex={0}
      role="group"
      aria-label={label}
      {...props}
      onKeyDown={(event) => {
        onKeyDown?.(event)
        if (
          !event.defaultPrevented &&
          event.target === event.currentTarget &&
          (event.key === "Enter" || event.key === " ")
        ) {
          event.preventDefault()
          onSelect()
        }
      }}
      style={{ ...props.style, height }}
      className={cn(
        "relative min-w-0 border border-border bg-background text-table outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
        !draggable && "nodrag nopan",
        kind === "connector" && "bg-muted/40",
        related && "border-foreground/25",
        selected &&
          "border-ring ring-2 ring-ring/50 ring-offset-1 ring-offset-background",
        selected && kind === "entity" && "bg-muted/40",
        external && "border-dashed",
        className
      )}
    >
      {inputs.map((input) => (
        <Handle
          key={input.id}
          id={input.id}
          type="target"
          position={input.side === "left" ? Position.Left : Position.Right}
          style={{
            top: input.y,
            width: 1,
            height: 1,
            minWidth: 0,
            minHeight: 0,
            border: 0,
          }}
          isConnectable={false}
          className="pointer-events-none opacity-0"
        />
      ))}
      <div ref={content} className="min-w-0">
        {children}
      </div>
      {outputs.map((output) => (
        <Handle
          key={output.id}
          id={output.id}
          type="source"
          position={output.side === "left" ? Position.Left : Position.Right}
          style={{
            top: output.y,
            width: 1,
            height: 1,
            minWidth: 0,
            minHeight: 0,
            border: 0,
          }}
          isConnectable={false}
          className="pointer-events-none opacity-0"
        />
      ))}
    </div>
  )
}
