import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api } from '../api'
import type { CashTransaction } from '../api/types'
import { DataTable } from '../components/DataTable'
import { ConfirmButton, ErrorAlert, LoadingButton, Panel } from '../components/kit'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { StatusTag } from '../components/StatusTag'
import { errorMessage } from '../lib/errors'
import { formatDateTime, label } from '../lib/format'
import { useStaffNames } from '../lib/hooks'
import { formatMoney } from '../lib/money'
import { notify } from '../lib/notify'

/** Maker-checker: what tellers started, waiting for a branch manager. */
export function ApprovalsPage() {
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
      notify.success(`${label(t.kind)} of ${formatMoney(t.amount, t.currency)}: ${label(t.status).toLowerCase()}`)
      refresh()
    },
    onError: (err) => {
      notify.error(errorMessage(err))
      refresh()
    },
  })

  return (
    <>
      <PageHeader
        title="Approvals"
        subtitle="Cash movements over the teller's limit, and vault floats. You can't approve your own."
        extra={
          <LoadingButton variant="outline" onClick={() => void refetch()} loading={isFetching}>
            Refresh
          </LoadingButton>
        }
      />
      <ErrorAlert error={error} className="mb-4" />
      <Panel>
        <DataTable<CashTransaction>
          rowKey="id"
          loading={isLoading}
          rows={data ?? []}
          empty="Nothing is waiting for you."
          columns={[
            { title: 'Asked', render: (t) => formatDateTime(t.created_at) },
            { title: 'Kind', render: (t) => label(t.kind) },
            {
              title: 'Account',
              render: (t) =>
                t.account_id ? (
                  <Link className="font-semibold" to={`/accounts/${t.account_id}`}>
                    {t.account_number ?? 'Open'}
                  </Link>
                ) : (
                  '—'
                ),
            },
            { title: 'Asked by', render: (t) => staffName(t.maker_staff_id) },
            { title: 'Amount', align: 'right', render: (t) => <Money amount={t.amount} currency={t.currency} /> },
            { title: 'Note', wrap: true, render: (t) => t.note || '—' },
            { title: 'Status', render: (t) => <StatusTag value={t.status} /> },
            {
              title: '',
              align: 'right',
              render: (t) => (
                <div className="flex justify-end gap-2">
                  <ConfirmButton
                    size="sm"
                    title={`Approve ${label(t.kind).toLowerCase()} of ${formatMoney(t.amount, t.currency)}?`}
                    confirmLabel="Approve"
                    loading={approve.isPending && approve.variables?.id === t.id}
                    onConfirm={() => approve.mutateAsync(t).catch(() => undefined)}
                  >
                    Approve
                  </ConfirmButton>
                  <ReasonButton
                    label="Reject"
                    title="Reject"
                    danger
                    size="sm"
                    description={
                      <p className="m-0">
                        {label(t.kind)} of {formatMoney(t.amount, t.currency)}
                      </p>
                    }
                    onConfirm={(reason) =>
                      api.reject(t.id, reason).then(() => {
                        notify.success('Rejected')
                        refresh()
                      })
                    }
                  />
                </div>
              ),
            },
          ]}
        />
      </Panel>
    </>
  )
}
