import { Fragment, useEffect, type ReactNode } from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { ReactQueryDevtools } from "@tanstack/react-query-devtools"
import { BrowserRouter, Navigate, Outlet, Route, Routes, useLocation } from "react-router"
import { AppLayout } from "@/components/AppLayout"
import { useLanguage } from "@/i18n"
import { ProtectedRoute } from "@/components/ProtectedRoute"
import { NotJSONError } from "@/lib/api"
import { PROJECT_BASE } from "@/lib/base"
import { DESTINATIONS, LEGACY_REDIRECTS } from "@/lib/nav"
import { BudgetPage } from "@/pages/BudgetPage"
import { CIPage } from "@/pages/CIPage"
import { TestsPage } from "@/pages/TestsPage"
import { GraphPage } from "@/pages/GraphPage"
import { KanbanPage } from "@/pages/KanbanPage"
import { ListPage } from "@/pages/ListPage"
import { LoginPage } from "@/pages/LoginPage"
import { MilestonesPage } from "@/pages/MilestonesPage"
import { NowPage } from "@/pages/NowPage"
import { PacePage } from "@/pages/PacePage"
import { PlanPage } from "@/pages/PlanPage"
import { PortfolioPage } from "@/pages/PortfolioPage"
import { ReleasesPage } from "@/pages/ReleasesPage"
import { StakeholderSummaryPage } from "@/pages/StakeholderSummaryPage"
import { TaskPage } from "@/pages/TaskPage"
import { ClientPage } from "@/pages/ClientPage"
import { QuotaPage } from "@/pages/QuotaPage"
import { LogsPage } from "@/pages/LogsPage"
import { SettingsPage } from "@/pages/SettingsPage"
import { SkillsPage } from "@/pages/SkillsPage"
import { KnowledgePage } from "@/pages/KnowledgePage"
import { FindingsPage } from "@/pages/FindingsPage"
import { ToolsPage } from "@/pages/ToolsPage"
import { UsagePage } from "@/pages/UsagePage"
import { WelcomePage } from "@/pages/WelcomePage"
import { SharePage } from "@/pages/SharePage"

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 5_000,
      refetchOnWindowFocus: false,
      // The default three, except for an answer that asking again will not turn into data.
      retry: (failures, error) => failures < 3 && !(error instanceof NotJSONError),
    },
  },
})

// One element per tab path in lib/nav.ts DESTINATIONS.
const PAGES: Record<string, ReactNode> = {
  "/": <NowPage />,
  "/now/portfolio": <PortfolioPage />,
  "/now/releases": <ReleasesPage />,
  "/work/list": <ListPage />,
  "/work/plan": <PlanPage />,
  "/work/kanban": <KanbanPage />,
  "/work/graph": <GraphPage />,
  "/work/phases": <MilestonesPage />,
  "/work/pace": <PacePage />,
  "/cost/budget": <BudgetPage />,
  "/cost/usage": <UsagePage />,
  "/delivery/client": <ClientPage />,
  "/delivery/summary": <StakeholderSummaryPage />,
  "/delivery/ci": <CIPage />,
  "/delivery/tests": <TestsPage />,
  "/delivery/share": <SharePage />,
  "/system/providers": <QuotaPage />,
  "/system/tools": <ToolsPage />,
  "/system/skills": <SkillsPage />,
  "/system/knowledge": <KnowledgePage />,
  "/system/findings": <FindingsPage />,
  "/system/settings": <SettingsPage />,
  "/system/logs": <LogsPage />,
}

/** A redirect that keeps the query string, so filters and `?token=` survive it. */
function Redirect({ to }: { to: string }) {
  const { search, hash } = useLocation()
  const [path, query] = to.split("?")
  const merged = new URLSearchParams(search)
  new URLSearchParams(query).forEach((v, k) => merged.set(k, v))
  const qs = merged.toString()
  return <Navigate to={`${path}${qs ? `?${qs}` : ""}${hash}`} replace />
}

/** From a project of a portfolio to the list: outside the router's basename, so another page load. */
function ToPortfolio() {
  useEffect(() => window.location.replace("/"), [])
  return null
}

function Shell() {
  return (
    <ProtectedRoute>
      <AppLayout>
        <Outlet />
      </AppLayout>
    </ProtectedRoute>
  )
}

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/welcome" element={<WelcomePage />} />
      {/* First, so it wins over the tab's page, which asks this server for a list it does not have. */}
      {PROJECT_BASE ? <Route path="/now/portfolio" element={<ToPortfolio />} /> : null}
      <Route element={<Shell />}>
        {Object.entries(PAGES).map(([path, element]) => (
          <Route key={path} path={path} element={element} />
        ))}
        <Route path="/work/tasks/:id" element={<TaskPage />} />
      </Route>
      {Object.entries(LEGACY_REDIRECTS).map(([from, to]) => (
        <Route key={from} path={from} element={<Redirect to={to} />} />
      ))}
      {/* A destination's own address opens its first page; logs open over any page. */}
      {/* Derived from the nav, so the redirect and the first tab cannot drift apart (#549). */}
      {DESTINATIONS.map((d) => (
        <Route key={d.id} path={`/${d.id}`} element={<Redirect to={d.tabs[0].to} />} />
      ))}
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}

// The router starts at `/`, in dev and in prod, except for a project of a
// portfolio, which starts at `/p/<id>` (lib/base.ts): the routes above are the
// same, and every link, redirect and navigate() gets the prefix from here.

// Components read strings through the plain t(), so a language switch
// remounts the routes under a new key; the query cache above keeps its data.
// ponytail: remount drops local UI state (an open dialog), fine for a rare switch.
function LanguageRoot({ children }: { children: ReactNode }) {
  return <Fragment key={useLanguage()}>{children}</Fragment>
}

export default function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter basename={PROJECT_BASE || "/"}>
        <LanguageRoot>
          <AppRoutes />
        </LanguageRoot>
      </BrowserRouter>
      <ReactQueryDevtools initialIsOpen={false} />
    </QueryClientProvider>
  )
}
