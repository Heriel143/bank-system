import { ArrowLeftOutlined } from '@ant-design/icons'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, Button, Card, Col, Descriptions, Empty, Row, Skeleton, Space, Table, Timeline, Typography } from 'antd'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '../api'
import type { Account, Customer, Review } from '../api/types'
import { useCan } from '../auth/context'
import { AccountMoney } from '../components/AccountMoney'
import { CustomerLoans } from '../components/CustomerLoans'
import { DocumentViewer } from '../components/DocumentViewer'
import { KycDecision } from '../components/KycDecision'
import { Money } from '../components/Money'
import { OpenAccountButton } from '../components/OpenAccountButton'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { StatusTag } from '../components/StatusTag'
import { errorMessage } from '../lib/errors'
import { formatDate, formatDateTime, fullName, label } from '../lib/format'
import { useBranches, useStaffNames } from '../lib/hooks'

function Details({ c }: { c: Customer }) {
  const { branchName } = useBranches()
  return (
    <Descriptions column={1} size="small" bordered labelStyle={{ width: 160 }}>
      <Descriptions.Item label="Customer number">{c.customer_number}</Descriptions.Item>
      <Descriptions.Item label="Status"><StatusTag value={c.status} /></Descriptions.Item>
      {c.risk_rating && <Descriptions.Item label="Risk rating"><StatusTag value={c.risk_rating} /></Descriptions.Item>}
      <Descriptions.Item label="Name">{fullName(c)}</Descriptions.Item>
      <Descriptions.Item label="Date of birth">{formatDate(c.date_of_birth)}</Descriptions.Item>
      <Descriptions.Item label="Gender">{label(c.gender)}</Descriptions.Item>
      <Descriptions.Item label="Phone">{c.phone}</Descriptions.Item>
      <Descriptions.Item label="Nationality">{c.nationality}</Descriptions.Item>
      <Descriptions.Item label="NIDA number">
        <Typography.Text copyable={!!c.nida_number}>{c.nida_number || '—'}</Typography.Text>
      </Descriptions.Item>
      <Descriptions.Item label="Address">{[c.street, c.district, c.region].filter(Boolean).join(', ')}</Descriptions.Item>
      <Descriptions.Item label="Occupation">{c.occupation || '—'}</Descriptions.Item>
      <Descriptions.Item label="Home branch">{branchName(c.home_branch_id)}</Descriptions.Item>
      <Descriptions.Item label="KYC submitted">{formatDateTime(c.kyc_submitted_at)}</Descriptions.Item>
      <Descriptions.Item label="Joined">{formatDateTime(c.created_at)}</Descriptions.Item>
    </Descriptions>
  )
}

function Reviews({ reviews }: { reviews: Review[] }) {
  const { staffName } = useStaffNames()
  if (reviews.length === 0) return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="No decisions yet" />
  return (
    <Timeline
      items={reviews.map((r) => ({
        color: r.decision === 'approve' ? 'green' : r.decision === 'reject' ? 'red' : 'blue',
        children: (
          <>
            <StatusTag value={r.decision} /> {r.risk_rating && <StatusTag value={r.risk_rating} />}
            <Typography.Text type="secondary">
              {' '}
              {formatDateTime(r.decided_at)} · {staffName(r.reviewer_staff_id)}
            </Typography.Text>
            {r.reason && <div>{r.reason}</div>}
          </>
        ),
      }))}
    />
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
    <Col xs={24}>
      <AccountMoney accounts={data} />
    </Col>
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
    <Card title="Accounts" extra={canOpen && <OpenAccountButton customer={customer} />}>
      {error && <Alert type="error" showIcon title={errorMessage(error)} />}
      <Table<Account>
        rowKey="id"
        size="small"
        loading={isLoading}
        dataSource={data ?? []}
        pagination={false}
        locale={{ emptyText: customer.status === 'active' ? 'No accounts yet' : 'Accounts open once KYC is approved' }}
        columns={[
          { title: 'Number', render: (_, a) => <Link to={`/accounts/${a.id}`}>{a.account_number}</Link> },
          { title: 'Product', render: (_, a) => a.product.name },
          { title: 'Branch', render: (_, a) => branchName(a.branch_id) },
          { title: 'Status', render: (_, a) => <StatusTag value={a.status} /> },
          { title: 'Balance', align: 'right', render: (_, a) => <Money amount={a.balance} currency={a.currency} /> },
        ]}
      />
    </Card>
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

  if (isLoading) return <Skeleton active />
  if (error || !data) return <Alert type="error" showIcon title={errorMessage(error)} />
  const c = data.customer
  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['customer', id] })
    void queryClient.invalidateQueries({ queryKey: ['customers'] })
  }

  return (
    <>
      <PageHeader
        title={
          <Space>
            <Button type="text" icon={<ArrowLeftOutlined />} onClick={() => navigate(review ? '/kyc' : '/customers')} />
            {fullName(c)} <StatusTag value={c.status} />
          </Space>
        }
        subtitle={c.customer_number}
        extra={
          <Space wrap>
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
          </Space>
        }
      />
      {review && c.status !== 'kyc_submitted' && (
        <Alert type="info" showIcon style={{ marginBottom: 16 }} title={`This customer is no longer waiting for review: ${label(c.status)}.`} />
      )}
      <Row gutter={[16, 16]}>
        <Col xs={24} xl={review ? 10 : 12}>
          <Card title="Details"><Details c={c} /></Card>
        </Col>
        <Col xs={24} xl={review ? 14 : 12}>
          <Card title="Documents">
            {canSeeDocs ? (
              <DocumentViewer customerId={c.id} documents={data.documents} />
            ) : (
              <Typography.Text type="secondary">
                {data.documents.length} document(s). Only KYC officers and managers open them.
              </Typography.Text>
            )}
          </Card>
        </Col>
        <Col xs={24} xl={review ? 10 : 12}>
          <Card title="KYC decisions"><Reviews reviews={data.reviews} /></Card>
        </Col>
        {!review && (
          <Col xs={24} xl={12}>
            <Accounts customer={c} />
          </Col>
        )}
        {!review && (
          <Col xs={24}>
            <CustomerLoans customer={c} />
          </Col>
        )}
        {!review && <CustomerMoney customer={c} />}
      </Row>
    </>
  )
}
