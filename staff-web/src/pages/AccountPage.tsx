import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '../api'
import type { Entry } from '../api/types'
import { useCan } from '../auth/context'
import { AccountMoney } from '../components/AccountMoney'
import { DataTable } from '../components/DataTable'
import { DetailList, ErrorAlert, LoadingButton, Panel } from '../components/kit'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { StatusTag } from '../components/StatusTag'
import { Button } from '../components/ui/button'
import { Skeleton } from '../components/ui/skeleton'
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

  if (account.isLoading) return <Skeleton className="h-64 w-full rounded-lg" />
  if (account.error || !account.data) return <ErrorAlert error={account.error ?? new Error('Account not found')} />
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
          <span className="flex flex-wrap items-center gap-3">
            <Button variant="ghost" size="icon" aria-label="Back" onClick={() => navigate(-1)}>
              <ArrowLeft aria-hidden="true" />
            </Button>
            {a.account_number} <StatusTag value={a.status} />
          </span>
        }
        subtitle={a.product.name}
        extra={
          (canChange || canReactivate) && (
            <>
              {canReactivate && a.status === 'dormant' && (
                <ReasonButton label="Reactivate" title="Reactivate account" onConfirm={reactivate} />
              )}
              {canChange && a.status === 'active' && <ReasonButton label="Freeze" title="Freeze account" danger onConfirm={change('freeze')} />}
              {canChange && a.status === 'frozen' && <ReasonButton label="Unfreeze" title="Unfreeze account" onConfirm={change('unfreeze')} />}
              {canChange && a.status !== 'closed' && <ReasonButton label="Close" title="Close account" danger onConfirm={change('close')} />}
            </>
          )
        }
      />
      <div className="grid gap-4">
        <Panel>
          <DetailList
            columns={3}
            items={[
              { label: 'Balance', children: <span className="text-xl font-semibold"><Money amount={a.balance} currency={a.currency} /></span> },
              { label: 'Customer', children: <Link to={`/customers/${a.customer_id}`}>Open customer</Link> },
              { label: 'Branch', children: branchName(a.branch_id) },
              { label: 'Minimum balance', children: formatMoney(a.product.min_balance, a.currency) },
              { label: 'Daily withdrawal limit', children: formatMoney(a.product.daily_withdrawal_limit, a.currency) },
              { label: 'Opened', children: `${formatDateTime(a.opened_at)} (${a.opened_channel})` },
            ]}
          />
        </Panel>
        <AccountMoney accounts={[a]} />
        <Panel title="History">
          <ErrorAlert error={history.error} />
          <DataTable<Entry>
            rowKey="id"
            loading={history.isLoading}
            rows={history.data?.pages.flatMap((p) => p.entries) ?? []}
            empty="No money has moved yet."
            columns={[
              { title: 'When', render: (e) => formatDateTime(e.at) },
              { title: 'Description', wrap: true, dataIndex: 'description' },
              {
                title: 'Amount',
                align: 'right',
                render: (e) => <Money amount={e.direction === 'credit' ? e.amount : -e.amount} currency={e.currency} signed />,
              },
            ]}
          />
          {history.hasNextPage && (
            <div className="flex justify-center">
              <LoadingButton variant="outline" onClick={() => void history.fetchNextPage()} loading={history.isFetchingNextPage}>
                Older
              </LoadingButton>
            </div>
          )}
        </Panel>
      </div>
    </>
  )
}
