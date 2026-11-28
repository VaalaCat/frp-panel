import { Badge } from "@/components/ui/badge"
import { updateOverflowTitle } from "@/lib/utils"

export function TagList({ tags }: { tags: readonly string[] }) {
  if (!tags.length) return <span className="color-muted">—</span>
  return (
    <div className="flex flex-wrap items-center gap-1">
      {tags.map((tag) => (
        <Badge key={tag} variant="secondary" className="max-w-32 text-ui">
          <span
            className="min-w-0 truncate"
            onMouseEnter={updateOverflowTitle}
            onFocus={updateOverflowTitle}
          >
            {tag}
          </span>
        </Badge>
      ))}
    </div>
  )
}
