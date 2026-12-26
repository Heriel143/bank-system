import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '../api'
import type { Account, LoanApplication } from '../api/types'
import { useMe } from '../auth/context'
import { DataTable } from '../components/DataTable'
import { ConfirmButton, DetailList, ErrorAlert, Note, Panel, Steps } from '../components/kit'
import { AffordabilityTag, QuoteSchedule } from '../components/LoanBits'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { Pill, StatusTag } from '../components/StatusTag'
import { Button } from '../components/ui/button'
import { Skeleton } from '../components/ui/skeleton'
import { errorMessage } from '../lib/errors'
import { formatDateTime, fullName, label } from '../lib/format'
import { useBranches, useStaffNames } from '../lib/hooks'
import { aboveLimit, AFFORDABILITY_PERCENT, affordabilityPercent, applicationActions, formatBps } from '../lib/loans'
import { formatMoney } from '../lib/money'
import { notify } from '../lib/notify'

/** Review is the application's path through maker-checker: who did each step, and why. */
function Review({ app }: { app: LoanApplication }) {
  const { staffName } = useStaffNames()
  const declined = app.status === 'declined'
  const rejected = app.status === 'rejected'
  const cancelled = app.status === 'cancelled'
  const order = ['submitted', 'recommended', 'approved', 'disbursed']
  const reached = declined ? 1 : rejected ? 2 : cancelled ? 0 : order.indexOf(app.status) + 1
  const decided = app.decided_at ? `${staffName(app.decided_by)} · ${formatDateTime(app.decided_at)}` : undefined
  const items = [
    { title: 'Applied', description: `${label(app.channel)} · ${formatDateTime(app.created_at)}` },
    {
      title: declined ? 'Declined' : 'Recommended',
      description: declined
        ? decided
        : app.recommended_at
          ? `${staffName(app.recommended_by)} · ${formatDateTime(app.recommended_at)}`
          : 'By a loan officer',
      content: declined ? app.decision_reason : app.recommend_reason,
    },
    {
      title: rejected ? 'Rejected' : 'Approved',
      description: decided && !declined ? decided : aboveLimit(app) ? 'By a branch manager' : 'By another officer or a manager',
      content: declined ? undefined : app.decision_reason,
    },
    {
      title: 'Disbursed',
      description: app.loan_id ? <Link to={`/loans/${app.loan_id}`}>Open the loan</Link> : 'By an officer or a manager',
    },
  ]
  return (
    <Steps
      current={Math.min(reached, items.length - 1)}
      status={declined || rejected || cancelled ? 'error' : app.status === 'disbursed' ? 'finish' : 'process'}
      items={items.map((i) => ({
        title: i.title,
        content: (
          <>
            {i.description}
            {i.content && <div className="text-foreground">“{i.content}”</div>}
          </>
        ),
      }))}
    />
  )
}

/** Rule explains the maker-checker rule as it applies to this person, now. */
function Rule({ app }: { app: LoanApplication }) {
  const me = useMe()
  const { staffName } = useStaffNames()
  const acts = applicationActions(me, app)
  const limit = formatMoney(app.product.approval_limit, app.product.currency)
  const above = aboveLimit(app)
  return (
    <div className="grid gap-3">
      <p className="m-0">
        {above ? (
          <>
            <Pill tone="info">Manager approves</Pill> This loan is above {app.product.name}'s approval limit of {limit}: only a branch
            manager may approve or reject it.
          </>
        ) : (
          <>Within {app.product.name}'s approval limit of {limit}: another loan officer or a branch manager approves it.</>
        )}
      </p>
      {app.recommended_by && (
        <p className="m-0 text-muted-foreground">
          Recommended by {app.recommended_by === me.id ? 'you' : staffName(app.recommended_by)}, who may not approve it.
        </p>
      )}
      {acts.blocked === 'recommender' && <Note title="You recommended this loan, so someone else must approve or reject it." />}
      {acts.blocked === 'above_limit' && <Note title="Above the approval limit: waiting for a branch manager." />}
    </div>
  )
}

function Customer({ app }: { app: LoanApplication }) {
  const { branchName } = useBranches()
  const customer = useQuery({ queryKey: ['customer', app.customer_id], queryFn: () => api.customer(app.customer_id) })
  const accounts = useQuery({ queryKey: ['accounts', app.customer_id], queryFn: () => api.customerAccounts(app.customer_id) })
  const c = customer.data?.customer
  return (
    <Panel title="Customer" extra={<Link to={`/customers/${app.customer_id}`}>Open</Link>}>
      <ErrorAlert error={customer.error} />
      {c && (
        <DetailList
          items={[
            { label: 'Name', children: fullName(c) },
            { label: 'Number', children: c.customer_number },
            { label: 'Status', children: <StatusTag value={c.status} /> },
            ...(c.risk_rating ? [{ label: 'Risk rating', children: <StatusTag value={c.risk_rating} /> }] : []),
            { label: 'Occupation', children: c.occupation || '—' },
            { label: 'Phone', children: c.phone },
          ]}
        />
      )}
      <DataTable<Account>
        rowKey="id"
        loading={accounts.isLoading}
        rows={accounts.data ?? []}
        empty="No accounts"
        columns={[
          {
            title: 'Account',
            render: (a) => (
              <span className="flex flex-wrap items-center gap-2">
                <Link className="font-semibold" to={`/accounts/${a.id}`}>{a.account_number}</Link>
                {a.id === app.repayment_account_id && <Pill tone="info">Repays the loan</Pill>}
              </span>
            ),
          },
          { title: 'Product', render: (a) => a.product.name },
          { title: 'Branch', render: (a) => branchName(a.branch_id) },
          { title: 'Status', render: (a) => <StatusTag value={a.status} /> },
          { title: 'Balance', align: 'right', render: (a) => <Money amount={a.balance} currency={a.currency} /> },
        ]}
      />
    </Panel>
  )
}

/** QuoteCard is what the loan costs, and its schedule, if it were disbursed today. */
function QuoteCard({ app }: { app: LoanApplication }) {
  const live = ['submitted', 'recommended', 'approved'].includes(app.status)
  const quote = useQuery({
    queryKey: ['loan-quote', app.product.id, app.amount, app.term_months],
    queryFn: () => api.loanQuote(app.product.id, app.amount, app.term_months),
    enabled: live,
  })
  const cur = app.product.currency
  if (!live) return null
  return (
    <Panel title="Quote and schedule" extra={<span className="text-[13px] text-muted-foreground">If disbursed today</span>}>
      {quote.isLoading && <Skeleton className="h-40 w-full" />}
      <ErrorAlert error={quote.error} />
      {quote.data && (
        <>
          <DetailList
            items={[
              { label: 'Monthly instalment', children: <Money amount={quote.data.instalment} currency={cur} /> },
              { label: 'Total interest', children: <Money amount={quote.data.total_interest} currency={cur} /> },
              { label: `Processing fee (${formatBps(app.product.processing_fee_bps)})`, children: <Money amount={quote.data.fee} currency={cur} /> },
              { label: 'Total repaid', children: <Money amount={quote.data.total_repaid} currency={cur} /> },
              { label: 'Reaches the account', children: <Money amount={quote.data.net_disbursed} currency={cur} /> },
            ]}
          />
          <QuoteSchedule schedule={quote.data.schedule} currency={cur} />
        </>
      )}
    </Panel>
  )
}

/** One loan application: affordability, quote, customer, and the review buttons this person may use. */
export function LoanApplicationPage() {
  const { id = '' } = useParams()
  const me = useMe()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { data: app, isLoading, error } = useQuery({ queryKey: ['loan-application', id], queryFn: () => api.loanApplication(id) })
  // One application comes without the customer's name (only lists carry it): it's read from the customer.
  const customerId = app?.customer_id ?? ''
  const customer = useQuery({ queryKey: ['customer', customerId], queryFn: () => api.customer(customerId), enabled: !!customerId })

  if (isLoading) return <Skeleton className="h-64 w-full rounded-lg" />
  if (error || !app) return <ErrorAlert error={error ?? new Error('Application not found')} />

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['loan-application', id] })
    void queryClient.invalidateQueries({ queryKey: ['loan-applications'] })
    void queryClient.invalidateQueries({ queryKey: ['customer-loans', app.customer_id] })
  }
  /** step runs a review step, refreshing whatever happens: a refusal often means the application moved on. */
  const step = (run: () => Promise<unknown>, done: string) =>
    run().then(
      () => {
        notify.success(done)
        refresh()
      },
      (err) => {
        refresh()
        throw err
      },
    )
  const acts = applicationActions(me, app)
  const cur = app.product.currency
  const name = app.customer_name || (customer.data ? fullName(customer.data.customer) : 'the customer')
  const number = app.customer_number || customer.data?.customer.customer_number
  const pct = affordabilityPercent(app)
  const summary = (
    <p className="m-0">
      {app.number}: {formatMoney(app.amount, cur)} over {app.term_months} months for {name}.
    </p>
  )

  return (
    <>
      <PageHeader
        title={
          <span className="flex flex-wrap items-center gap-3">
            <Button variant="ghost" size="icon" aria-label="Back" onClick={() => navigate(`/loans/applications?status=${app.status}`)}>
              <ArrowLeft aria-hidden="true" />
            </Button>
            {app.number} <StatusTag value={app.status} />
          </span>
        }
        subtitle={`${app.product.name} for ${name}`}
        extra={
          <>
            {acts.recommend && (
              <ReasonButton label="Recommend" title="Recommend loan" okText="Recommend" required={false} primary description={summary}
                onConfirm={(reason) => step(() => api.reviewLoan(app.id, 'recommend', reason), 'Recommended: waiting for approval')} />
            )}
            {acts.decline && (
              <ReasonButton label="Decline" title="Decline application" okText="Decline" danger description={summary}
                onConfirm={(reason) => step(() => api.reviewLoan(app.id, 'decline', reason), 'Declined: the customer is told why')} />
            )}
            {acts.approve && (
              <ReasonButton label="Approve" title="Approve loan" okText="Approve" required={false} primary description={summary}
                onConfirm={(reason) => step(() => api.reviewLoan(app.id, 'approve', reason), 'Approved: ready to disburse')} />
            )}
            {acts.reject && (
              <ReasonButton label="Reject" title="Reject loan" okText="Reject" danger description={summary}
                onConfirm={(reason) => step(() => api.reviewLoan(app.id, 'reject', reason), 'Rejected: the customer is told why')} />
            )}
            {acts.disburse && (
              <ConfirmButton
                title="Disburse this loan?"
                description={`${formatMoney(app.amount, cur)} less the processing fee goes to the repayment account.`}
                confirmLabel="Disburse"
                onConfirm={() =>
                  api.disburseLoan(app.id).then(
                    (loan) => {
                      notify.success(loan.status === 'active' ? `Disbursed: ${loan.number}` : `Disbursing ${loan.number}…`)
                      refresh()
                      navigate(`/loans/${loan.id}`)
                    },
                    (err) => {
                      notify.error(errorMessage(err))
                      refresh()
                    },
                  )
                }
              >
                Disburse
              </ConfirmButton>
            )}
          </>
        }
      />
      {!app.affordable && (
        <Note
          tone="wait"
          className="mb-4"
          title={`With this loan, the customer's instalments would take ${pct ?? '?'}% of their monthly income, above the ${AFFORDABILITY_PERCENT}% the bank allows without a closer look.`}
        />
      )}
      <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-[14fr_10fr]">
        <Panel title="Application">
          <DetailList
            items={[
              {
                label: 'Customer',
                children: (
                  <>
                    <Link className="font-semibold" to={`/customers/${app.customer_id}`}>{name}</Link> {number}
                  </>
                ),
              },
              { label: 'Product', children: app.product.name },
              { label: 'Amount', children: <Money amount={app.amount} currency={cur} /> },
              { label: 'Term', children: `${app.term_months} months` },
              { label: 'Rate', children: `${formatBps(app.product.annual_rate_bps)} a year, reducing balance` },
              { label: 'Instalment', children: <Money amount={app.instalment} currency={cur} /> },
              { label: 'Monthly income', children: <Money amount={app.monthly_income} currency={cur} /> },
              { label: 'Existing instalments', children: <Money amount={app.existing_instalments} currency={cur} /> },
              { label: 'Affordability', wide: true, children: <AffordabilityTag app={app} /> },
              { label: 'Purpose', wide: true, children: app.purpose || '—' },
            ]}
          />
        </Panel>
        <Panel title="Review">
          <Rule app={app} />
          <Review app={app} />
        </Panel>
        <QuoteCard app={app} />
        <Customer app={app} />
      </div>
    </>
  )
}
