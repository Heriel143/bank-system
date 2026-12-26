import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '../api'
import type { Account, Customer, Review } from '../api/types'
import { useCan } from '../auth/context'
import { AccountMoney } from '../components/AccountMoney'
import { CustomerLoans } from '../components/CustomerLoans'
import { DataTable } from '../components/DataTable'
import { DocumentViewer } from '../components/DocumentViewer'
import { CopyText, DetailList, ErrorAlert, Note, Panel } from '../components/kit'
import { KycDecision } from '../components/KycDecision'
import { Money } from '../components/Money'
import { OpenAccountButton } from '../components/OpenAccountButton'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { StatusTag } from '../components/StatusTag'
import { Button } from '../components/ui/button'
import { Skeleton } from '../components/ui/skeleton'
import { formatDate, formatDateTime, fullName, label } from '../lib/format'
import { useBranches, useStaffNames } from '../lib/hooks'

function Details({ c }: { c: Customer }) {
  const { branchName } = useBranches()
  return (
    <DetailList
      items={[
        { label: 'Customer number', children: c.customer_number },
        { label: 'Status', children: <StatusTag value={c.status} /> },
        ...(c.risk_rating ? [{ label: 'Risk rating', children: <StatusTag value={c.risk_rating} /> }] : []),
        { label: 'Name', children: fullName(c) },
        { label: 'Date of birth', children: formatDate(c.date_of_birth) },
        { label: 'Gender', children: label(c.gender) },
        { label: 'Phone', children: c.phone },
        { label: 'Nationality', children: c.nationality },
        { label: 'NIDA number', children: c.nida_number ? <CopyText text={c.nida_number} /> : '—' },
        { label: 'Address', children: [c.street, c.district, c.region].filter(Boolean).join(', ') },
        { label: 'Occupation', children: c.occupation || '—' },
        { label: 'Home branch', children: branchName(c.home_branch_id) },
        { label: 'KYC submitted', children: formatDateTime(c.kyc_submitted_at) },
        { label: 'Joined', children: formatDateTime(c.created_at) },
      ]}
    />
  )
}

function Reviews({ reviews }: { reviews: Review[] }) {
  const { staffName } = useStaffNames()
  if (reviews.length === 0) return <p className="m-0 py-4 text-center text-muted-foreground">No decisions yet</p>
  return (
    <ol className="m-0 grid list-none gap-4 border-l-2 border-border p-0 pl-5">
      {reviews.map((r, i) => (
        <li key={i} className="relative">
          <span
            className={`absolute top-1.5 -left-[27px] size-3 rounded-full ${
              r.decision.startsWith('approve') ? 'bg-money-in' : r.decision.startsWith('reject') ? 'bg-destructive' : 'bg-lilac'
            }`}
            aria-hidden="true"
          />
          <div className="flex flex-wrap items-center gap-2">
            <StatusTag value={r.decision} /> {r.risk_rating && <StatusTag value={r.risk_rating} />}
            <span className="text-[13px] text-muted-foreground">
              {formatDateTime(r.decided_at)} · {staffName(r.reviewer_staff_id)}
            </span>
          </div>
          {r.reason && <p className="m-0 mt-1">{r.reason}</p>}
        </li>
      ))}
    </ol>
  )
}

/** CustomerMoney is the statements and charges of the customer's accounts, once there are some. */
function CustomerMoney({ customer }: { customer: Customer }) {
  const { data } = useQuery({
    queryKey: ['accounts', customer.id],
    queryFn: () => api.customerAccounts(customer.id),
  })
  if (!data?.length) return null
  return (
    <div className="xl:col-span-2">
      <AccountMoney accounts={data} />
    </div>
  )
}

function Accounts({ customer }: { customer: Customer }) {
  const canOpen = useCan('account.open')
  const { branchName } = useBranches()
  const { data, isLoading, error } = useQuery({
    queryKey: ['accounts', customer.id],
    queryFn: () => api.customerAccounts(customer.id),
  })
  return (
    <Panel title="Accounts" extra={canOpen && <OpenAccountButton customer={customer} />}>
      <ErrorAlert error={error} />
      <DataTable<Account>
        rowKey="id"
        loading={isLoading}
        rows={data ?? []}
        empty={customer.status === 'active' ? 'No accounts yet' : 'Accounts open once KYC is approved'}
        columns={[
          { title: 'Number', render: (a) => <Link className="font-semibold" to={`/accounts/${a.id}`}>{a.account_number}</Link> },
          { title: 'Product', render: (a) => a.product.name },
          { title: 'Branch', render: (a) => branchName(a.branch_id) },
          { title: 'Status', render: (a) => <StatusTag value={a.status} /> },
          { title: 'Balance', align: 'right', render: (a) => <Money amount={a.balance} currency={a.currency} /> },
        ]}
      />
    </Panel>
  )
}

/**
 * CustomerPage is everything about one customer. As the KYC review screen
 * (review), it puts the details beside the documents, with the decision on top.
 */
export function CustomerPage({ review = false }: { review?: boolean }) {
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const canDecide = useCan('kyc.decide')
  const canSeeDocs = useCan('documents.view')
  const canSuspend = useCan('customer.suspend')
  const { data, isLoading, error } = useQuery({ queryKey: ['customer', id], queryFn: () => api.customer(id) })

  if (isLoading) return <Skeleton className="h-64 w-full rounded-lg" />
  if (error || !data) return <ErrorAlert error={error ?? new Error('Customer not found')} />
  const c = data.customer
  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['customer', id] })
    void queryClient.invalidateQueries({ queryKey: ['customers'] })
  }

  return (
    <>
      <PageHeader
        title={
          <span className="flex flex-wrap items-center gap-3">
            <Button variant="ghost" size="icon" aria-label="Back" onClick={() => navigate(review ? '/kyc' : '/customers')}>
              <ArrowLeft aria-hidden="true" />
            </Button>
            {fullName(c)} <StatusTag value={c.status} />
          </span>
        }
        subtitle={c.customer_number}
        extra={
          <>
            {canDecide && c.status === 'kyc_submitted' && (
              <KycDecision customer={c} onDone={() => review && navigate('/kyc')} />
            )}
            {canSuspend && c.status === 'active' && (
              <ReasonButton label="Suspend" title="Suspend customer" danger
                onConfirm={(reason) => api.setCustomerStatus(c.id, 'suspend', reason).then(refresh)} />
            )}
            {canSuspend && c.status === 'suspended' && (
              <ReasonButton label="Reactivate" title="Reactivate customer"
                onConfirm={(reason) => api.setCustomerStatus(c.id, 'reactivate', reason).then(refresh)} />
            )}
          </>
        }
      />
      {review && c.status !== 'kyc_submitted' && (
        <Note className="mb-4" title={`This customer is no longer waiting for review: ${label(c.status)}.`} />
      )}
      <div className={`grid grid-cols-1 gap-4 ${review ? 'xl:grid-cols-[10fr_14fr]' : 'xl:grid-cols-2'}`}>
        <Panel title="Details">
          <Details c={c} />
        </Panel>
        <Panel title="Documents">
          {canSeeDocs ? (
            <DocumentViewer customerId={c.id} documents={data.documents} />
          ) : (
            <p className="m-0 text-muted-foreground">
              {data.documents.length} document(s). Only KYC officers and managers open them.
            </p>
          )}
        </Panel>
        <Panel title="KYC decisions">
          <Reviews reviews={data.reviews} />
        </Panel>
        {!review && <Accounts customer={c} />}
        {!review && (
          <div className="xl:col-span-2">
            <CustomerLoans customer={c} />
          </div>
        )}
        {!review && <CustomerMoney customer={c} />}
      </div>
    </>
  )
}
