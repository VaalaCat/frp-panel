import { cn } from "cn"
import { BrandLogo } from "@/components/brand-logo"

function Spinner({ className, ...props }: React.ComponentProps<"svg">) {
  return (
    <BrandLogo
      data-slot="spinner"
      role="status"
      aria-label="Loading"
      animation="loading"
      className={cn("inline-block size-4 align-[-0.125em]", className)}
      {...props}
    />
  )
}

export { Spinner }
