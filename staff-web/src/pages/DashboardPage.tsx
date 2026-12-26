import {
  BankOutlined,
  CheckSquareOutlined,
  SafetyCertificateOutlined,
  UserOutlined,
  WalletOutlined,
} from '@ant-design/icons'
import { useQuery } from '@tanstack/react-query'
import { Alert, Card, Col, Row, Skeleton, Statistic } from 'antd'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { api } from '../api'
import { useMe } from '../auth/context'
import { can } from '../auth/roles'
import { PageHeader } from '../components/PageHeader'
import { errorMessage } from '../lib/errors'
import { useBranches } from '../lib/hooks'
import { brand } from '../theme'

function Tile({ title, value, icon, to, highlight }: { title: string; value: number; icon: ReactNode; to?: string; highlight?: boolean }) {
  const card = (
    <Card hoverable={!!to} style={highlight && value > 0 ? { borderColor: brand.gold, borderWidth: 2 } : undefined}>
      <Statistic title={title} value={value} prefix={icon} styles={{ content: { color: brand.green } }} />
    </Card>
  )
  return <Col xs={24} sm={12} lg={8} xl={6}>{to ? <Link to={to}>{card}</Link> : card}</Col>
}

export function DashboardPage() {
  const me = useMe()
  const { branchName } = useBranches()
  const { data, isLoading, error } = useQuery({ queryKey: ['dashboard'], queryFn: api.dashboard, refetchInterval: 30_000 })
  const firstName = me.full_name.split(' ')[0]

  return (
    <>
      <PageHeader
        title={`Karibu, ${firstName}`}
        subtitle={me.branch_id ? `Today at ${branchName(me.branch_id)}` : 'Today across every branch'}
      />
      {error && <Alert type="error" showIcon title={errorMessage(error)} />}
      {isLoading && <Skeleton active />}
      {data && (
        <Row gutter={[16, 16]}>
          <Tile
            title="Waiting for KYC review"
            value={data.kyc_waiting}
            icon={<SafetyCertificateOutlined />}
            to={can(me.roles, 'documents.view') ? '/kyc' : undefined}
            highlight
          />
          <Tile
            title="Cash waiting for approval"
            value={data.approvals_waiting}
            icon={<CheckSquareOutlined />}
            to={can(me.roles, 'cash.approve') ? '/approvals' : undefined}
            highlight
          />
          <Tile title="Active customers" value={data.active_customers} icon={<UserOutlined />} to="/customers" />
          <Tile title="Open accounts" value={data.open_accounts} icon={<BankOutlined />} />
          <Tile
            title="Open tills"
            value={data.open_tills}
            icon={<WalletOutlined />}
            to={can(me.roles, 'cash.handle') ? '/teller' : undefined}
          />
        </Row>
      )}
    </>
  )
}
