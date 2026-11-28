import { useEffect, useRef } from "react"

// 挂载时为 true，卸载时为 false。在 effect 里设置，兼容 StrictMode 的二次挂载。
export function useMountedRef(): { readonly current: boolean } {
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])
  return mounted
}
