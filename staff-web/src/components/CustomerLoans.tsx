import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api } from '../api'
import type { Customer, Loan, LoanApplication } from '../api/types'
import { useCan } from '../auth/context'
import { formatDateTime } from '../lib/format'
import { ApplyLoanButton } from './ApplyLoanButton'
import { DataTable } from './DataTable'
import { ErrorAlert, Panel } from './kit'
import { ClassTag } from './LoanBits'
import { Money } from './Money'
import { StatusTag } from './StatusTag'

/** CustomerLoans is a customer's loans and applications, with applying at the branch for a loan officer. */
export function CustomerLoans({ customer }: { customer: Customer }) {
  const canApply = useCan('loan.apply')
  const canSeeApplications = useCan('loan.applications')
  const { data, isLoading, error } = useQuery({
    queryKey: ['customer-loans', customer.id],
    queryFn: () => api.customerLoans(customer.id),
  })
  // Disbursed applications show as their loan.
  const open = (data?.applications ?? []).filter((a) => a.status !== 'disbursed')
  return (
    <Panel title="Loans" extra={canApply && customer.status === 'active' && <ApplyLoanButton customer={customer} />}>
      <ErrorAlert error={error} />
      <DataTable<Loan>
        rowKey="id"
        loading={isLoading}
        rows={data?.loans ?? []}
        empty="No loans"
        columns={[
          { title: 'Loan', render: (l) => <Link className="font-semibold" to={`/loans/${l.id}`}>{l.number}</Link> },
          { title: 'Product', render: (l) => l.product.name },
          { title: 'Principal', align: 'right', render: (l) => <Money amount={l.principal} currency={l.product.currency} /> },
          { title: 'Outstanding', align: 'right', render: (l) => <Money amount={l.outstanding} currency={l.product.currency} /> },
          { title: 'Class', render: (l) => <ClassTag value={l.classification} /> },
          { title: 'Status', render: (l) => <StatusTag value={l.status} /> },
        ]}
      />
      {open.length > 0 && (
        <>
          <h3 className="m-0 mt-2 text-base font-semibold">Applications</h3>
          <DataTable<LoanApplication>
            rowKey="id"
            rows={open}
            columns={[
              {
                title: 'Application',
                render: (a) =>
                  canSeeApplications ? (
                    <Link className="font-semibold" to={`/loans/applications/${a.id}`}>{a.number}</Link>
                  ) : (
                    a.number
                  ),
              },
              { title: 'Product', render: (a) => a.product.name },
              { title: 'Amount', align: 'right', render: (a) => <Money amount={a.amount} currency={a.product.currency} /> },
              { title: 'Applied', render: (a) => formatDateTime(a.created_at) },
              { title: 'Status', render: (a) => <StatusTag value={a.status} /> },
            ]}
          />
        </>
      )}
    </Panel>
  )
}
