import { useQuery } from '@tanstack/react-query'
import { Alert, Card, Table, Typography } from 'antd'
import { Link } from 'react-router'
import { api } from '../api'
import type { Customer, Loan, LoanApplication } from '../api/types'
import { useCan } from '../auth/context'
import { formatDateTime } from '../lib/format'
import { errorMessage } from '../lib/errors'
import { ApplyLoanButton } from './ApplyLoanButton'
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
    <Card title="Loans" extra={canApply && customer.status === 'active' && <ApplyLoanButton customer={customer} />}>
      {error && <Alert type="error" showIcon title={errorMessage(error)} />}
      <Table<Loan>
        rowKey="id"
        size="small"
        loading={isLoading}
        dataSource={data?.loans ?? []}
        pagination={false}
        locale={{ emptyText: 'No loans' }}
        columns={[
          { title: 'Loan', render: (_, l) => <Link to={`/loans/${l.id}`}>{l.number}</Link> },
          { title: 'Product', render: (_, l) => l.product.name },
          { title: 'Principal', align: 'right', render: (_, l) => <Money amount={l.principal} currency={l.product.currency} /> },
          { title: 'Outstanding', align: 'right', render: (_, l) => <Money amount={l.outstanding} currency={l.product.currency} /> },
          { title: 'Class', render: (_, l) => <ClassTag value={l.classification} /> },
          { title: 'Status', render: (_, l) => <StatusTag value={l.status} /> },
        ]}
      />
      {open.length > 0 && (
        <>
          <Typography.Title level={5} style={{ marginTop: 16 }}>Applications</Typography.Title>
          <Table<LoanApplication>
            rowKey="id"
            size="small"
            dataSource={open}
            pagination={false}
            columns={[
              {
                title: 'Application',
                render: (_, a) => (canSeeApplications ? <Link to={`/loans/applications/${a.id}`}>{a.number}</Link> : a.number),
              },
              { title: 'Product', render: (_, a) => a.product.name },
              { title: 'Amount', align: 'right', render: (_, a) => <Money amount={a.amount} currency={a.product.currency} /> },
              { title: 'Applied', render: (_, a) => formatDateTime(a.created_at) },
              { title: 'Status', render: (_, a) => <StatusTag value={a.status} /> },
            ]}
          />
        </>
      )}
    </Card>
  )
}
