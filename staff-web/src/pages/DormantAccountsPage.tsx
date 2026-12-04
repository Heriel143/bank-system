import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, App, Button, Card, Table, Typography } from 'antd'
import { Link } from 'react-router'
import { api } from '../api'
import type { Account } from '../api/types'
import { useCan } from '../auth/context'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { errorMessage } from '../lib/errors'
import { formatDate } from '../lib/format'
import { useBranches } from '../lib/hooks'

/** Accounts nobody has taken money from in a year, at the branch (or all, for head office). */
export function DormantAccountsPage() {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const canReactivate = useCan('account.reactivate')
  const { branchName } = useBranches()
  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['dormant-accounts'],
    queryFn: api.dormantAccounts,
  })

  return (
    <>
      <PageHeader
        title="Dormant accounts"
        subtitle="No money moved out by the customer for a year. They still receive money and earn interest; the customer can't send until a branch manager reactivates them."
        extra={<Button onClick={() => void refetch()} loading={isFetching}>Refresh</Button>}
      />
      {error && <Alert type="error" showIcon title={errorMessage(error)} style={{ marginBottom: 16 }} />}
      {!canReactivate && (
        <Alert type="info" showIcon style={{ marginBottom: 16 }} title="Only a branch manager can reactivate an account." />
      )}
      <Card>
        <Table<Account>
          rowKey="id"
          loading={isLoading}
          dataSource={data ?? []}
          pagination={{ pageSize: 20, hideOnSinglePage: true }}
          locale={{ emptyText: 'No dormant accounts.' }}
          columns={[
            { title: 'Number', render: (_, a) => <Link to={`/accounts/${a.id}`}>{a.account_number}</Link> },
            { title: 'Product', render: (_, a) => a.product.name },
            { title: 'Customer', render: (_, a) => <Link to={`/customers/${a.customer_id}`}>Open customer</Link> },
            { title: 'Branch', render: (_, a) => branchName(a.branch_id) },
            { title: 'Opened', render: (_, a) => formatDate(a.opened_at) },
            { title: 'Balance', align: 'right', render: (_, a) => <Money amount={a.balance} currency={a.currency} /> },
            {
              title: '',
              align: 'right',
              render: (_, a) =>
                canReactivate && (
                  <ReasonButton
                    label="Reactivate"
                    title="Reactivate account"
                    buttonProps={{ size: 'small' }}
                    description={
                      <Typography.Paragraph>
                        {a.account_number}: confirm you've seen the customer, or heard from them, before reactivating.
                      </Typography.Paragraph>
                    }
                    onConfirm={(reason) =>
                      api.reactivateAccount(a.id, reason).then(() => {
                        message.success(`${a.account_number} is active again`)
                        void queryClient.invalidateQueries({ queryKey: ['dormant-accounts'] })
                        void queryClient.invalidateQueries({ queryKey: ['account', a.id] })
                      })
                    }
                  />
                ),
            },
          ]}
        />
      </Card>
    </>
  )
}
