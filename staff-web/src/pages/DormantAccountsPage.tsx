import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api } from '../api'
import type { Account } from '../api/types'
import { useCan } from '../auth/context'
import { DataTable } from '../components/DataTable'
import { ErrorAlert, LoadingButton, Note, Panel } from '../components/kit'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { formatDate } from '../lib/format'
import { useBranches } from '../lib/hooks'
import { notify } from '../lib/notify'

/** Accounts nobody has taken money from in a year, at the branch (or all, for head office). */
export function DormantAccountsPage() {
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
        extra={
          <LoadingButton variant="outline" onClick={() => void refetch()} loading={isFetching}>
            Refresh
          </LoadingButton>
        }
      />
      <ErrorAlert error={error} className="mb-4" />
      {!canReactivate && <Note className="mb-4" title="Only a branch manager can reactivate an account." />}
      <Panel>
        <DataTable<Account>
          rowKey="id"
          loading={isLoading}
          rows={data ?? []}
          pageSize={20}
          empty="No dormant accounts."
          columns={[
            { title: 'Number', render: (a) => <Link className="font-semibold" to={`/accounts/${a.id}`}>{a.account_number}</Link> },
            { title: 'Product', render: (a) => a.product.name },
            { title: 'Customer', render: (a) => <Link to={`/customers/${a.customer_id}`}>Open customer</Link> },
            { title: 'Branch', render: (a) => branchName(a.branch_id) },
            { title: 'Opened', render: (a) => formatDate(a.opened_at) },
            { title: 'Balance', align: 'right', render: (a) => <Money amount={a.balance} currency={a.currency} /> },
            {
              title: '',
              align: 'right',
              render: (a) =>
                canReactivate && (
                  <ReasonButton
                    label="Reactivate"
                    title="Reactivate account"
                    size="sm"
                    description={
                      <p className="m-0">
                        {a.account_number}: confirm you've seen the customer, or heard from them, before reactivating.
                      </p>
                    }
                    onConfirm={(reason) =>
                      api.reactivateAccount(a.id, reason).then(() => {
                        notify.success(`${a.account_number} is active again`)
                        void queryClient.invalidateQueries({ queryKey: ['dormant-accounts'] })
                        void queryClient.invalidateQueries({ queryKey: ['account', a.id] })
                      })
                    }
                  />
                ),
            },
          ]}
        />
      </Panel>
    </>
  )
}
