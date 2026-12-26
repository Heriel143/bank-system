import { ArrowLeftOutlined } from '@ant-design/icons'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, Button, Card, Descriptions, Flex, Skeleton, Space, Table } from 'antd'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '../api'
import type { Entry } from '../api/types'
import { useCan } from '../auth/context'
import { AccountMoney } from '../components/AccountMoney'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { StatusTag } from '../components/StatusTag'
import { errorMessage } from '../lib/errors'
import { formatDateTime } from '../lib/format'
import { formatMoney } from '../lib/money'
import { useBranches } from '../lib/hooks'

export function AccountPage() {
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const canChange = useCan('account.change')
  const canReactivate = useCan('account.reactivate')
  const { branchName } = useBranches()
  const account = useQuery({ queryKey: ['account', id], queryFn: () => api.account(id) })
  const history = useInfiniteQuery({
    queryKey: ['account', id, 'history'],
    queryFn: ({ pageParam }) => api.accountHistory(id, pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor || undefined,
  })

  if (account.isLoading) return <Skeleton active />
  if (account.error || !account.data) return <Alert type="error" showIcon title={errorMessage(account.error)} />
  const a = account.data
  const change = (kind: 'freeze' | 'unfreeze' | 'close') => (reason: string) =>
    api.changeAccount(a.id, kind, reason).then(() => queryClient.invalidateQueries({ queryKey: ['account', id] }))
  const reactivate = (reason: string) =>
    api.reactivateAccount(a.id, reason).then(() => {
      void queryClient.invalidateQueries({ queryKey: ['account', id] })
      void queryClient.invalidateQueries({ queryKey: ['dormant-accounts'] })
    })

  return (
    <>
      <PageHeader
        title={
          <Space>
            <Button type="text" icon={<ArrowLeftOutlined />} onClick={() => navigate(-1)} />
            {a.account_number} <StatusTag value={a.status} />
          </Space>
        }
        subtitle={a.product.name}
        extra={
          (canChange || canReactivate) && (
            <Space>
              {canReactivate && a.status === 'dormant' && (
                <ReasonButton label="Reactivate" title="Reactivate account" onConfirm={reactivate} />
              )}
              {canChange && a.status === 'active' && <ReasonButton label="Freeze" title="Freeze account" danger onConfirm={change('freeze')} />}
              {canChange && a.status === 'frozen' && <ReasonButton label="Unfreeze" title="Unfreeze account" onConfirm={change('unfreeze')} />}
              {canChange && a.status !== 'closed' && <ReasonButton label="Close" title="Close account" danger onConfirm={change('close')} />}
            </Space>
          )
        }
      />
      <Card style={{ marginBottom: 16 }}>
        <Descriptions column={{ xs: 1, md: 3 }} size="small">
          <Descriptions.Item label="Balance"><Money amount={a.balance} currency={a.currency} /></Descriptions.Item>
          <Descriptions.Item label="Customer"><Link to={`/customers/${a.customer_id}`}>Open customer</Link></Descriptions.Item>
          <Descriptions.Item label="Branch">{branchName(a.branch_id)}</Descriptions.Item>
          <Descriptions.Item label="Minimum balance">{formatMoney(a.product.min_balance, a.currency)}</Descriptions.Item>
          <Descriptions.Item label="Daily withdrawal limit">{formatMoney(a.product.daily_withdrawal_limit, a.currency)}</Descriptions.Item>
          <Descriptions.Item label="Opened">{formatDateTime(a.opened_at)} ({a.opened_channel})</Descriptions.Item>
        </Descriptions>
      </Card>
      <div style={{ marginBottom: 16 }}>
        <AccountMoney accounts={[a]} />
      </div>
      <Card title="History">
        {history.error && <Alert type="error" showIcon title={errorMessage(history.error)} />}
        <Table<Entry>
          rowKey="id"
          size="small"
          loading={history.isLoading}
          dataSource={history.data?.pages.flatMap((p) => p.entries) ?? []}
          pagination={false}
          columns={[
            { title: 'When', render: (_, e) => formatDateTime(e.at) },
            { title: 'Description', dataIndex: 'description' },
            {
              title: 'Amount',
              align: 'right',
              render: (_, e) => <Money amount={e.direction === 'credit' ? e.amount : -e.amount} currency={e.currency} signed />,
            },
          ]}
        />
        {history.hasNextPage && (
          <Flex justify="center" style={{ marginTop: 16 }}>
            <Button onClick={() => void history.fetchNextPage()} loading={history.isFetchingNextPage}>Older</Button>
          </Flex>
        )}
      </Card>
    </>
  )
}
