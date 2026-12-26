import { useQuery } from '@tanstack/react-query'
import {
  ArrowLeftRight,
  Banknote,
  ChartPie,
  CircleCheck,
  Clock,
  FileCheck,
  House,
  Landmark,
  LogOut,
  MessagesSquare,
  ShieldCheck,
  Store,
  Timer,
  UserRound,
  Users,
  Wallet,
  type LucideIcon,
} from 'lucide-react'
import { Suspense, type CSSProperties } from 'react'
import { Link, Outlet, useLocation, useNavigate } from 'react-router'
import { api } from '../api'
import { useAuth, useMe } from '../auth/context'
import { can, navFor, navGroupLabels, roleLabels, type NavGroup, type NavItem } from '../auth/roles'
import { useBranches } from '../lib/hooks'
import { brand } from '../theme'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from './ui/dropdown-menu'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarTrigger,
} from './ui/sidebar'
import { Skeleton } from './ui/skeleton'

const icons: Record<string, LucideIcon> = {
  dashboard: House,
  kyc: ShieldCheck,
  customers: UserRound,
  support: MessagesSquare,
  teller: Wallet,
  approvals: CircleCheck,
  transfers: ArrowLeftRight,
  vaults: Landmark,
  dormant: Clock,
  'loan-applications': FileCheck,
  loans: Banknote,
  portfolio: ChartPie,
  staff: Users,
  branches: Store,
  jobs: Timer,
}

/** selectedKey is the menu item for a path: the longest one that starts it. */
function selectedKey(pathname: string, items: NavItem[]): string | undefined {
  return items
    .filter((i) => (i.path === '/' ? pathname === '/' : pathname === i.path || pathname.startsWith(i.path + '/')))
    .sort((a, b) => b.path.length - a.path.length)[0]?.key
}

/** useCounts is what waits in the queues this person works: shown on the menu. */
function useCounts(): Record<string, number> {
  const me = useMe()
  const dashboard = useQuery({
    queryKey: ['dashboard'],
    queryFn: api.dashboard,
    refetchInterval: 30_000,
    enabled: can(me.roles, 'documents.view') || can(me.roles, 'cash.approve'),
  })
  const support = useQuery({
    queryKey: ['support-cases', 'open'],
    queryFn: () => api.supportCases('open'),
    refetchInterval: 30_000,
    enabled: can(me.roles, 'support.answer'),
  })
  return {
    kyc: dashboard.data?.kyc_waiting ?? 0,
    approvals: dashboard.data?.approvals_waiting ?? 0,
    support: support.data?.length ?? 0,
  }
}

export function AppLayout() {
  const me = useMe()
  const { logout } = useAuth()
  const { branchName } = useBranches()
  const navigate = useNavigate()
  const location = useLocation()
  const items = navFor(me.roles)
  const selected = selectedKey(location.pathname, items)
  const counts = useCounts()
  const groups = [...new Set(items.map((i) => i.group))] as NavGroup[]

  const signOut = () => {
    // The next person to sign in starts on Today, not on this page.
    navigate('/login', { replace: true })
    void logout()
  }

  return (
    <SidebarProvider style={{ '--sidebar-width': '16.5rem' } as CSSProperties}>
      <Sidebar variant="floating" className="p-3 pr-0 [&_[data-slot=sidebar-inner]]:rounded-xl [&_[data-slot=sidebar-inner]]:border-0">
        <SidebarHeader className="px-4 pt-5 pb-3">
          <Link to="/" className="flex items-center gap-3 text-sidebar-foreground no-underline">
            <span className="brand-tile grid size-10 place-items-center rounded-md font-bold text-[#181512]" aria-hidden="true">
              {brand.name.charAt(0)}
            </span>
            <span className="leading-tight">
              <span className="block text-[17px] font-bold text-white">{brand.name}</span>
              <span className="block text-xs text-[#BDB3A7]">{brand.portalName}</span>
            </span>
          </Link>
        </SidebarHeader>
        <SidebarContent>
          <nav aria-label="Main">
            {groups.map((group) => (
              <SidebarGroup key={group} className="py-1">
                {navGroupLabels[group] && (
                  <SidebarGroupLabel className="text-[11px] font-semibold tracking-[0.08em] text-[#A39889] uppercase">
                    {navGroupLabels[group]}
                  </SidebarGroupLabel>
                )}
                <SidebarMenu>
                  {items
                    .filter((i) => i.group === group)
                    .map((item) => {
                      const Icon = icons[item.key]
                      const count = counts[item.key] ?? 0
                      return (
                        <SidebarMenuItem key={item.key}>
                          <SidebarMenuButton
                            asChild
                            isActive={item.key === selected}
                            className="h-10 rounded-full px-3 text-[14px] font-medium text-sidebar-foreground hover:text-white data-[active=true]:bg-sidebar-primary data-[active=true]:text-sidebar-primary-foreground"
                          >
                            <Link to={item.path}>
                              {Icon && <Icon aria-hidden="true" />}
                              <span>{item.label}</span>
                            </Link>
                          </SidebarMenuButton>
                          {count > 0 && (
                            <SidebarMenuBadge
                              className="top-2.5 right-2 rounded-full bg-ember px-2 text-xs font-bold text-white peer-data-[active=true]/menu-button:bg-[#181512] peer-data-[active=true]/menu-button:text-white"
                              aria-label={`${count} waiting`}
                            >
                              {count}
                            </SidebarMenuBadge>
                          )}
                        </SidebarMenuItem>
                      )
                    })}
                </SidebarMenu>
              </SidebarGroup>
            ))}
          </nav>
        </SidebarContent>
        <SidebarFooter className="border-t border-sidebar-border px-4 py-4">
          <DropdownMenu>
            <DropdownMenuTrigger className="flex w-full items-center gap-3 rounded-lg text-left outline-none focus-visible:ring-2 focus-visible:ring-sidebar-ring">
              <span className="grid size-9 shrink-0 place-items-center rounded-full bg-sidebar-accent text-sm font-bold text-white" aria-hidden="true">
                {me.full_name.charAt(0)}
              </span>
              <span className="min-w-0 leading-tight">
                <span className="block truncate text-sm font-semibold text-white">{me.full_name}</span>
                <span className="block truncate text-xs text-[#BDB3A7]">
                  {me.roles.map((r) => roleLabels[r]).join(', ')}
                </span>
                <span className="block truncate text-xs text-[#BDB3A7]">{branchName(me.branch_id)}</span>
              </span>
            </DropdownMenuTrigger>
            <DropdownMenuContent side="top" align="start" className="w-56">
              <DropdownMenuItem onSelect={signOut}>
                <LogOut aria-hidden="true" />
                Sign out
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </SidebarFooter>
      </Sidebar>
      <SidebarInset className="min-w-0 bg-background">
        {/* On a phone the menu is a sheet: this opens it. */}
        <div className="flex items-center gap-2 px-4 pt-4 md:hidden">
          <SidebarTrigger aria-label="Open the menu" />
          <span className="font-semibold">{brand.name}</span>
        </div>
        <div className="mx-auto w-full max-w-[1400px] p-5 md:p-7">
          <Suspense fallback={<Skeleton className="h-64 w-full rounded-lg" />}>
            <Outlet />
          </Suspense>
        </div>
      </SidebarInset>
    </SidebarProvider>
  )
}
