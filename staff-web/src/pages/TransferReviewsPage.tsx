import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api } from '../api'
import type { Transfer } from '../api/types'
import { DataTable } from '../components/DataTable'
import { ErrorAlert, LoadingButton, Panel } from '../components/kit'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { Pill } from '../components/StatusTag'
import { Tooltip, TooltipContent, TooltipTrigger } from '../components/ui/tooltip'
import { formatDateTime, label } from '../lib/format'
import { formatMoney } from '../lib/money'
import { notify } from '../lib/notify'
import { riskReason } from '../lib/risk'

function Reasons({ codes }: { codes?: string[] }) {
  if (!codes?.length) return <span className="text-muted-foreground">—</span>
  return (
    <div className="grid gap-1.5">
      {codes.map((code) => {
        const r = riskReason(code)
        return (
          <div key={code}>
            <Tooltip>
              <TooltipTrigger asChild>
                <span tabIndex={0}>
                  <Pill tone="wait">{r.title}</Pill>
                </span>
              </TooltipTrigger>
              <TooltipContent>{code}</TooltipContent>
            </Tooltip>{' '}
            <span className="text-xs text-muted-foreground">{r.explanation}</span>
          </div>
        )
      })}
    </div>
  )
}

function Summary({ t }: { t: Transfer }) {
  return (
    <p className="m-0">
      {formatMoney(t.amount, t.currency)} from {t.from_account_number} to {t.to_name} ({t.to_account_number})
    </p>
  )
}

/** Customer transfers the risk rules held, waiting for a reviewer. */
export function TransferReviewsPage() {
  const queryClient = useQueryClient()
  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['transfer-reviews'],
    queryFn: api.transferReviews,
    refetchInterval: 15_000,
  })
  const refresh = () => queryClient.invalidateQueries({ queryKey: ['transfer-reviews'] })

  return (
    <>
      <PageHeader
        title="Transfer reviews"
        subtitle="Customer transfers held by the risk rules. Approving sends the money; rejecting returns it to the sender."
        extra={
          <LoadingButton variant="outline" onClick={() => void refetch()} loading={isFetching}>
            Refresh
          </LoadingButton>
        }
      />
      <ErrorAlert error={error} className="mb-4" />
      <Panel>
        <DataTable<Transfer>
          rowKey="id"
          loading={isLoading}
          rows={data ?? []}
          empty="No transfers are waiting for review."
          columns={[
            { title: 'Sent', width: 150, render: (t) => formatDateTime(t.created_at) },
            {
              title: 'From',
              render: (t) => (
                <Link className="font-semibold" to={`/accounts/${t.from_account_id}`}>
                  {t.from_account_number ?? 'Open'}
                </Link>
              ),
            },
            {
              title: 'To',
              render: (t) => (
                <>
                  <div>{t.to_name || '—'}</div>
                  <div className="text-xs text-muted-foreground">{t.to_account_number}</div>
                </>
              ),
            },
            {
              title: 'Amount',
              align: 'right',
              render: (t) => (
                <>
                  <Money amount={t.amount} currency={t.currency} />
                  <div className="text-xs text-muted-foreground">fee {formatMoney(t.fee, t.currency)}</div>
                </>
              ),
            },
            { title: 'Note', wrap: true, render: (t) => t.note || '—' },
            { title: 'Why it was held', width: 360, wrap: true, render: (t) => <Reasons codes={t.risk_reasons} /> },
            {
              title: '',
              align: 'right',
              render: (t) => (
                <div className="flex justify-end gap-2">
                  <ReasonButton
                    label="Approve"
                    title="Approve transfer"
                    okText="Approve"
                    required={false}
                    primary
                    size="sm"
                    description={<Summary t={t} />}
                    onConfirm={(reason) =>
                      api.approveTransfer(t.id, reason).then(
                        (done) => {
                          if (done.status === 'failed') {
                            notify.error(`Approved, but it failed: ${done.failure_reason ?? 'unknown reason'}`)
                          } else {
                            notify.success(`Approved: ${label(done.status).toLowerCase()}`)
                          }
                          void refresh()
                        },
                        (err) => {
                          void refresh()
                          throw err
                        },
                      )
                    }
                  />
                  <ReasonButton
                    label="Reject"
                    title="Reject transfer"
                    okText="Reject"
                    danger
                    size="sm"
                    description={<Summary t={t} />}
                    onConfirm={(reason) =>
                      api.rejectTransfer(t.id, reason).then(() => {
                        notify.success('Rejected: the money stays with the sender')
                        void refresh()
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
