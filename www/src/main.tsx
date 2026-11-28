import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { createBrowserRouter, RouterProvider } from "react-router"
import { AppRouter } from "./router"
import { Providers } from "./components/providers"
import { RouteLoadError } from "./components/route-load-error"
import { initializeAppearance } from "./lib/appearance/preferences"
import { initializeI18n } from "./i18n"
import "./index.css"

initializeAppearance()
await initializeI18n()
const router = createBrowserRouter([
  {
    path: "*",
    errorElement: <RouteLoadError />,
    element: (
      <Providers>
        <AppRouter />
      </Providers>
    ),
  },
])
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <RouterProvider router={router} />
  </StrictMode>
)
