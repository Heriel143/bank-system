import {
  AuditOutlined,
  BankOutlined,
  CheckSquareOutlined,
  ClockCircleOutlined,
  CreditCardOutlined,
  CustomerServiceOutlined,
  DashboardOutlined,
  FieldTimeOutlined,
  FileDoneOutlined,
  LogoutOutlined,
  PieChartOutlined,
  SafetyCertificateOutlined,
  ShopOutlined,
  SwapOutlined,
  TeamOutlined,
  UserOutlined,
  WalletOutlined,
} from '@ant-design/icons'
import { Avatar, Dropdown, Layout, Menu, Skeleton, Space, Tag, Typography } from 'antd'
import { Suspense, useState, type ReactNode } from 'react'
import { Outlet, useLocation, useNavigate } from 'react-router'
import { useAuth, useMe } from '../auth/context'
import { navFor, roleLabels } from '../auth/roles'
import { useBranches } from '../lib/hooks'
import { brand } from '../theme'

const icons: Record<string, ReactNode> = {
  dashboard: <DashboardOutlined />,
  kyc: <SafetyCertificateOutlined />,
  customers: <UserOutlined />,
  teller: <WalletOutlined />,
  approvals: <CheckSquareOutlined />,
  'loan-applications': <FileDoneOutlined />,
  loans: <CreditCardOutlined />,
  portfolio: <PieChartOutlined />,
  transfers: <SwapOutlined />,
  dormant: <ClockCircleOutlined />,
  support: <CustomerServiceOutlined />,
  vaults: <BankOutlined />,
  staff: <TeamOutlined />,
  branches: <ShopOutlined />,
  jobs: <FieldTimeOutlined />,
}

/** selectedKey is the menu item for a path: the longest one that starts it. */
function selectedKey(pathname: string, items: { key: string; path: string }[]): string[] {
  const match = items
    .filter((i) => (i.path === '/' ? pathname === '/' : pathname === i.path || pathname.startsWith(i.path + '/')))
    .sort((a, b) => b.path.length - a.path.length)[0]
  return match ? [match.key] : []
}

export function AppLayout() {
  const me = useMe()
  const { logout } = useAuth()
  const { branchName } = useBranches()
  const navigate = useNavigate()
  const location = useLocation()
  const [collapsed, setCollapsed] = useState(false)
  const items = navFor(me.roles)

  return (
    <Layout style={{ minHeight: '100vh' }}>
      <Layout.Sider collapsible collapsed={collapsed} onCollapse={setCollapsed} breakpoint="lg" width={224}>
        <div
          style={{
            height: 64,
            display: 'flex',
            alignItems: 'center',
            gap: 10,
            padding: collapsed ? '0 24px' : '0 20px',
            color: '#fff',
            overflow: 'hidden',
            whiteSpace: 'nowrap',
          }}
        >
          <AuditOutlined style={{ fontSize: 22, color: brand.gold }} />
          {!collapsed && (
            <div style={{ lineHeight: 1.15 }}>
              <div style={{ fontWeight: 700, fontSize: 16 }}>{brand.name}</div>
              <div style={{ fontSize: 11, opacity: 0.75 }}>{brand.portalName}</div>
            </div>
          )}
        </div>
        <Menu
          theme="dark"
          mode="inline"
          selectedKeys={selectedKey(location.pathname, items)}
          items={items.map((i) => ({ key: i.key, icon: icons[i.key], label: i.label }))}
          onClick={({ key }) => navigate(items.find((i) => i.key === key)!.path)}
        />
      </Layout.Sider>
      <Layout>
        <Layout.Header
          style={{
            display: 'flex',
            justifyContent: 'flex-end',
            alignItems: 'center',
            padding: '0 24px',
            borderBottom: `3px solid ${brand.gold}`,
          }}
        >
          <Dropdown
            menu={{
              items: [
                {
                  key: 'logout',
                  icon: <LogoutOutlined />,
                  label: 'Sign out',
                  onClick: () => {
                    // The next person to sign in starts at the dashboard, not on this page.
                    navigate('/login', { replace: true })
                    void logout()
                  },
                },
              ],
            }}
          >
            <Space style={{ cursor: 'pointer' }}>
              <Avatar style={{ background: brand.green }}>{me.full_name.charAt(0)}</Avatar>
              <div style={{ lineHeight: 1.2 }}>
                <Typography.Text strong>{me.full_name}</Typography.Text>
                <br />
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {branchName(me.branch_id)}
                </Typography.Text>
              </div>
              <span>
                {me.roles.map((r) => (
                  <Tag key={r} color="green" style={{ marginInlineEnd: 4 }}>
                    {roleLabels[r]}
                  </Tag>
                ))}
              </span>
            </Space>
          </Dropdown>
        </Layout.Header>
        <Layout.Content style={{ padding: 24, maxWidth: 1400, width: '100%', margin: '0 auto' }}>
          <Suspense fallback={<Skeleton active />}>
            <Outlet />
          </Suspense>
        </Layout.Content>
      </Layout>
    </Layout>
  )
}
