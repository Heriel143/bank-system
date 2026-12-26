import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, App, Button, Card, Popconfirm, Space, Table } from 'antd'
import { Link } from 'react-router'
import { api } from '../api'
import type { CashTransaction } from '../api/types'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { StatusTag } from '../components/StatusTag'
import { errorMessage } from '../lib/errors'
import { formatDateTime, label } from '../lib/format'
import { useStaffNames } from '../lib/hooks'
import { formatMoney } from '../lib/money'

/** Maker-checker: what tellers started, waiting for a branch manager. */
export function ApprovalsPage() {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const { staffName } = useStaffNames()
  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['approvals'],
    queryFn: api.approvals,
    refetchInterval: 15_000,
  })
  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['approvals'] })
    void queryClient.invalidateQueries({ queryKey: ['dashboard'] })
    void queryClient.invalidateQueries({ queryKey: ['vaults'] })
  }
  const approve = useMutation({
    mutationFn: (t: CashTransaction) => api.approve(t.id),
    onSuccess: (t) => {
      message.success(`${label(t.kind)} of ${formatMoney(t.amount, t.currency)}: ${label(t.status).toLowerCase()}`)
      refresh()
    },
    onError: (err) => {
      message.error(errorMessage(err))
      refresh()
    },
  })

  return (
    <>
      <PageHeader
        title="Approvals"
        subtitle="Cash movements over the teller's limit, and vault floats. You can't approve your own."
        extra={<Button onClick={() => void refetch()} loading={isFetching}>Refresh</Button>}
      />
      {error && <Alert type="error" showIcon title={errorMessage(error)} style={{ marginBottom: 16 }} />}
      <Card>
        <Table<CashTransaction>
          rowKey="id"
          loading={isLoading}
          dataSource={data ?? []}
          pagination={false}
          locale={{ emptyText: 'Nothing is waiting for you.' }}
          columns={[
            { title: 'Asked', render: (_, t) => formatDateTime(t.created_at) },
            { title: 'Kind', render: (_, t) => label(t.kind) },
            {
              title: 'Account',
              render: (_, t) => (t.account_id ? <Link to={`/accounts/${t.account_id}`}>{t.account_number ?? 'Open'}</Link> : '—'),
            },
            { title: 'Asked by', render: (_, t) => staffName(t.maker_staff_id) },
            { title: 'Amount', align: 'right', render: (_, t) => <Money amount={t.amount} currency={t.currency} /> },
            { title: 'Note', render: (_, t) => t.note || '—' },
            { title: 'Status', render: (_, t) => <StatusTag value={t.status} /> },
            {
              title: '',
              align: 'right',
              render: (_, t) => (
                <Space>
                  <Popconfirm
                    title={`Approve ${label(t.kind).toLowerCase()} of ${formatMoney(t.amount, t.currency)}?`}
                    okText="Approve"
                    onConfirm={() => approve.mutateAsync(t).catch(() => undefined)}
                  >
                    <Button type="primary" size="small" loading={approve.isPending && approve.variables?.id === t.id}>
                      Approve
                    </Button>
                  </Popconfirm>
                  <ReasonButton
                    label="Reject"
                    title="Reject"
                    danger
                    buttonProps={{ size: 'small' }}
                    description={<p>{label(t.kind)} of {formatMoney(t.amount, t.currency)}</p>}
                    onConfirm={(reason) =>
                      api.reject(t.id, reason).then(() => {
                        message.success('Rejected')
                        refresh()
                      })
                    }
                  />
                </Space>
              ),
            },
          ]}
        />
      </Card>
    </>
  )
}
