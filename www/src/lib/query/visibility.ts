import { useSyncExternalStore } from "react"
import { focusManager } from "@tanstack/react-query"

const subscribe = focusManager.subscribe.bind(focusManager)
const isVisible = () => focusManager.isFocused()

export function usePageVisible() {
  return useSyncExternalStore(subscribe, isVisible)
}
