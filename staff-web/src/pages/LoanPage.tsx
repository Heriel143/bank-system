import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft } from 'lucide-react'
import { useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '../api'
import type { Loan, Payoff } from '../api/types'
import { useCan } from '../auth/context'
import { Field, FormDialog } from '../components/forms'
import { ConfirmButton, DetailList, ErrorAlert, Note, Panel, Stat } from '../components/kit'
import { ClassTag, InstalmentTable, PostingsTable } from '../components/LoanBits'
import { Money } from '../components/Money'
import { MoneyInput } from '../components/MoneyInput'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { StatusTag } from '../components/StatusTag'
import { Button } from '../components/ui/button'
import { Skeleton } from '../components/ui/skeleton'
import { errorMessage } from '../lib/errors'
import { formatDate, formatDateTime, fullName } from '../lib/format'
import { useBranches, useStaffNames } from '../lib/hooks'
import { classInfo, formatBps } from '../lib/loans'
import { formatMoney, parseMoney } from '../lib/money'
import { moneyCheck } from '../lib/moneyRules'
import { notify } from '../lib/notify'

function useRefreshLoan(loan: Loan) {
  const queryClient = useQueryClient()
  return () => {
    void queryClient.invalidateQueries({ queryKey: ['loan', loan.id] })
    void queryClient.invalidateQueries({ queryKey: ['loan-payoff', loan.id] })
    void queryClient.invalidateQueries({ queryKey: ['loans'] })
    void queryClient.invalidateQueries({ queryKey: ['loan-portfolio'] })
    void queryClient.invalidateQueries({ queryKey: ['customer-loans', loan.customer_id] })
    void queryClient.invalidateQueries({ queryKey: ['tills'] })
  }
}

/** RepaymentButton takes cash at the counter toward the loan, through the teller's open till. */
function RepaymentButton({ loan, payoff }: { loan: Loan; payoff?: Payoff }) {
  const refresh = useRefreshLoan(loan)
  const [open, setOpen] = useState(false)
  const { control, handleSubmit, reset, setValue } = useForm<{ amount: string }>({ defaultValues: { amount: '' } })
  const cur = loan.product.currency
  const due = loan.overdue > 0 ? loan.overdue : (loan.next_due?.owed ?? 0)
  const repay = useMutation({
    mutationFn: (amount: number) => api.repayLoan(loan.id, amount),
    onSuccess: ({ pending, repayment }) => {
      if (repayment.status === 'failed') {
        notify.error(`The repayment failed: ${repayment.failure_reason ?? 'unknown reason'}`)
      } else if (pending) {
        notify.info(`Taking ${formatMoney(repayment.amount, cur)}: it posts in a moment`)
      } else {
        notify.success(`Repaid ${formatMoney(repayment.amount, cur)}`)
      }
      setOpen(false)
      refresh()
    },
    onError: (err) => {
      notify.error(errorMessage(err))
      refresh()
    },
  })
  const fill = (minor: number) => setValue('amount', formatMoney(minor, cur).replace(/^\S+ /, ''), { shouldValidate: true })

  const check = (value: string) => {
    const base = moneyCheck(cur)(value)
    if (base !== true) return base
    const minor = parseMoney(value, cur)
    if (payoff && minor !== null && minor > payoff.amount) return `No more than the payoff, ${formatMoney(payoff.amount, cur)}`
    return true
  }

  return (
    <>
      <Button
        onClick={() => {
          reset({ amount: '' })
          setOpen(true)
        }}
      >
        Take repayment
      </Button>
      <FormDialog
        open={open}
        onOpenChange={setOpen}
        title={`Cash repayment for ${loan.number}`}
        description={`The customer pays cash at your counter; it goes into your open ${cur} till. Beyond what's due lowers every instalment to come.`}
        okText="Take repayment"
        busy={repay.isPending}
        onSubmit={handleSubmit((v) => repay.mutate(parseMoney(v.amount, cur)!))}
      >
        <DetailList
          columns={1}
          items={[
            ...(loan.overdue > 0 ? [{ label: 'Overdue now', children: <Money amount={loan.overdue} currency={cur} /> }] : []),
            ...(loan.next_due
              ? [{ label: `Next instalment (${formatDate(loan.next_due.due_date)})`, children: <Money amount={loan.next_due.owed} currency={cur} /> }]
              : []),
            ...(payoff ? [{ label: 'Clears the loan today', children: <Money amount={payoff.amount} currency={cur} /> }] : []),
          ]}
        />
        <Controller
          control={control}
          name="amount"
          rules={{ validate: check }}
          render={({ field, fieldState }) => (
            <Field id="repay-amount" label="Amount received" error={fieldState.error?.message}>
              <MoneyInput
                id="repay-amount"
                currency={cur}
                autoFocus
                value={field.value}
                onChange={field.onChange}
                onBlur={field.onBlur}
                invalid={!!fieldState.error}
                describedBy={fieldState.error ? 'repay-amount-error' : undefined}
              />
            </Field>
          )}
        />
        <div className="flex flex-wrap gap-2">
          {due > 0 && (
            <Button type="button" variant="outline" size="sm" onClick={() => fill(due)}>
              {loan.overdue > 0 ? 'Overdue' : 'Next instalment'}
            </Button>
          )}
          {payoff && payoff.amount > 0 && (
            <Button type="button" variant="outline" size="sm" onClick={() => fill(payoff.amount)}>
              Pay off in full
            </Button>
          )}
        </div>
      </FormDialog>
    </>
  )
}

/** WriteOff is a loss loan's write-off: a branch manager proposes, an admin confirms. */
function WriteOff({ loan }: { loan: Loan }) {
  const refresh = useRefreshLoan(loan)
  const { staffName } = useStaffNames()
  const canPropose = useCan('loan.writeoff.propose')
  const canConfirm = useCan('loan.writeoff.confirm')
  if (loan.status !== 'active') return null
  const proposed = !!loan.write_off_proposed_by
  const loss = loan.classification === 'loss'
  if (!proposed && !(loss && canPropose)) return null
  const cur = loan.product.currency
  const fail = (err: unknown) => {
    refresh()
    throw err
  }
  return (
    <Note
      tone={proposed ? 'wait' : 'info'}
      className="mb-4"
      title={
        proposed
          ? `Write-off proposed by ${staffName(loan.write_off_proposed_by)}: waiting for an admin to confirm it.`
          : 'This loan is classed as loss (over 360 days behind): a branch manager may propose writing it off.'
      }
    >
      <div className="grid gap-3">
        <span>{`Writing off takes ${formatMoney(loan.outstanding, cur)} off the books against the loan loss allowance. The customer still owes it.`}</span>
        {proposed && canConfirm ? (
          <div>
            <ConfirmButton
              title="Confirm the write-off?"
              description="This can't be undone."
              confirmLabel="Write off"
              destructive
              variant="destructive"
              onConfirm={() =>
                api.confirmWriteOff(loan.id).then(
                  () => {
                    notify.success(`${loan.number} written off`)
                    refresh()
                  },
                  (err) => {
                    notify.error(errorMessage(err))
                    refresh()
                  },
                )
              }
            >
              Confirm write-off
            </ConfirmButton>
          </div>
        ) : !proposed && canPropose ? (
          <div>
            <ReasonButton
              label="Propose write-off"
              title="Propose write-off"
              danger
              description={<p className="m-0">An admin must confirm it before {loan.number} leaves the books.</p>}
              onConfirm={(reason) =>
                api.proposeWriteOff(loan.id, reason).then(() => {
                  notify.success('Proposed: waiting for an admin')
                  refresh()
                }, fail)
              }
            />
          </div>
        ) : null}
      </div>
    </Note>
  )
}

function PayoffCard({ loan, payoff, error }: { loan: Loan; payoff?: Payoff; error: unknown }) {
  const cur = loan.product.currency
  return (
    <Panel title="Payoff" extra={payoff && <span className="text-[13px] text-muted-foreground">As of {formatDate(payoff.as_of)}</span>}>
      <ErrorAlert error={error} />
      {payoff && (
        <DetailList
          columns={1}
          items={[
            { label: 'Overdue', children: <Money amount={payoff.overdue} currency={cur} /> },
            { label: 'Principal not yet due', children: <Money amount={payoff.principal_outstanding} currency={cur} /> },
            { label: 'Interest since the last due date', children: <Money amount={payoff.accrued_interest} currency={cur} /> },
            {
              label: 'Clears the loan',
              children: (
                <span className="text-xl font-semibold">
                  <Money amount={payoff.amount} currency={cur} />
                </span>
              ),
            },
          ]}
        />
      )}
    </Panel>
  )
}

/** One loan: where it stands, its schedule and postings; repayments at the counter and write-off. */
export function LoanPage() {
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const { branchName } = useBranches()
  const canRepay = useCan('loan.repay')
  const canSeeApplications = useCan('loan.applications')
  const { data: loan, isLoading, error } = useQuery({ queryKey: ['loan', id], queryFn: () => api.loan(id) })
  const active = loan?.status === 'active'
  const payoff = useQuery({ queryKey: ['loan-payoff', id], queryFn: () => api.loanPayoff(id), enabled: active })
  const accountId = loan?.repayment_account_id ?? ''
  const account = useQuery({ queryKey: ['account', accountId], queryFn: () => api.account(accountId), enabled: !!accountId })
  // One loan comes without the customer's name (only lists carry it): it's read from the customer.
  const customerId = loan?.customer_id ?? ''
  const customer = useQuery({ queryKey: ['customer', customerId], queryFn: () => api.customer(customerId), enabled: !!customerId })

  if (isLoading) return <Skeleton className="h-64 w-full rounded-lg" />
  if (error || !loan) return <ErrorAlert error={error ?? new Error('Loan not found')} />
  const cur = loan.product.currency
  const behind = loan.days_in_arrears > 0

  return (
    <>
      <PageHeader
        title={
          <span className="flex flex-wrap items-center gap-3">
            <Button variant="ghost" size="icon" aria-label="Back" onClick={() => navigate('/loans')}>
              <ArrowLeft aria-hidden="true" />
            </Button>
            {loan.number} <StatusTag value={loan.status} /> <ClassTag value={loan.classification} />
          </span>
        }
        subtitle={
          <>
            {loan.product.name} for{' '}
            <Link to={`/customers/${loan.customer_id}`}>
              {loan.customer_name || (customer.data ? fullName(customer.data.customer) : 'the customer')}
            </Link>{' '}
            {loan.customer_number || customer.data?.customer.customer_number}
          </>
        }
        extra={canRepay && active && <RepaymentButton loan={loan} payoff={payoff.data} />}
      />
      <WriteOff loan={loan} />
      {loan.status === 'disbursing' && <Note className="mb-4" title="The disbursement is on its way to the ledger. Refresh in a moment." />}
      <div className="grid gap-4">
        <div className="grid grid-cols-2 gap-4 md:grid-cols-3 xl:grid-cols-6">
          <Panel className="glow">
            <Stat title="Outstanding" value={formatMoney(loan.outstanding, cur)} />
          </Panel>
          <Panel>
            <Stat title="Principal left" value={formatMoney(loan.principal_outstanding, cur)} />
          </Panel>
          <Panel>
            <Stat title="Overdue" value={<span className={loan.overdue > 0 ? 'text-destructive' : undefined}>{formatMoney(loan.overdue, cur)}</span>} />
          </Panel>
          <Panel>
            <Stat title="Days in arrears" value={<span className={behind ? 'text-destructive' : undefined}>{loan.days_in_arrears}</span>} />
          </Panel>
          <Panel>
            <Stat title="Classification" value={classInfo(loan.classification).label} note={classInfo(loan.classification).days} />
          </Panel>
          <Panel>
            <Stat
              title={loan.next_due ? `Next due ${formatDate(loan.next_due.due_date)}` : 'Next due'}
              value={loan.next_due ? formatMoney(loan.next_due.owed, cur) : '—'}
            />
          </Panel>
        </div>
        <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-[14fr_10fr]">
          <Panel title="Loan">
            <DetailList
              items={[
                { label: 'Principal', children: <Money amount={loan.principal} currency={cur} /> },
                { label: 'Processing fee', children: <Money amount={loan.fee} currency={cur} /> },
                { label: 'Rate', children: `${formatBps(loan.annual_rate_bps)} a year` },
                { label: 'Term', children: `${loan.term_months} months` },
                { label: 'Instalment', children: <Money amount={loan.instalment} currency={cur} /> },
                {
                  label: 'Late penalty',
                  children: `${formatBps(loan.product.penalty_bps)} a month after ${loan.product.grace_days} days' grace`,
                },
                {
                  label: 'Repaid from',
                  children: <Link to={`/accounts/${loan.repayment_account_id}`}>{account.data?.account_number ?? 'Account'}</Link>,
                },
                { label: 'Branch', children: branchName(loan.branch_id) },
                { label: 'Disbursed', children: formatDateTime(loan.disbursed_at) },
                ...(canSeeApplications
                  ? [{ label: 'Application', children: <Link to={`/loans/applications/${loan.application_id}`}>Open</Link> }]
                  : []),
                ...(loan.closed_at ? [{ label: 'Closed', children: formatDateTime(loan.closed_at) }] : []),
                ...(loan.written_off_at ? [{ label: 'Written off', children: formatDateTime(loan.written_off_at) }] : []),
              ]}
            />
          </Panel>
          {active ? (
            <PayoffCard loan={loan} payoff={payoff.data} error={payoff.error} />
          ) : (
            <Panel title="Payoff">
              <p className="m-0 text-muted-foreground">Nothing to pay off: the loan is {loan.status.replace('_', ' ')}.</p>
            </Panel>
          )}
        </div>
        <Panel title="Schedule">
          <InstalmentTable schedule={loan.schedule ?? []} currency={cur} />
        </Panel>
        <Panel title="Postings">
          <PostingsTable postings={loan.postings ?? []} currency={cur} />
        </Panel>
      </div>
    </>
  )
}
