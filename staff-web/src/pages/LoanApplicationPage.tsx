import { ArrowLeftOutlined } from '@ant-design/icons'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Descriptions,
  Popconfirm,
  Row,
  Skeleton,
  Space,
  Steps,
  Table,
  Tag,
  Typography,
} from 'antd'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '../api'
import type { Account, LoanApplication } from '../api/types'
import { useMe } from '../auth/context'
import { AffordabilityTag, QuoteSchedule } from '../components/LoanBits'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { StatusTag } from '../components/StatusTag'
import { errorMessage } from '../lib/errors'
import { formatDateTime, fullName, label } from '../lib/format'
import { useBranches, useStaffNames } from '../lib/hooks'
import { aboveLimit, AFFORDABILITY_PERCENT, affordabilityPercent, applicationActions, formatBps } from '../lib/loans'
import { formatMoney } from '../lib/money'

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
      orientation="vertical"
      size="small"
      current={Math.min(reached, items.length - 1)}
      status={declined || rejected || cancelled ? 'error' : app.status === 'disbursed' ? 'finish' : 'process'}
      items={items.map((i) => ({ title: i.title, content: <>{i.description}{i.content && <div>“{i.content}”</div>}</> }))}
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
    <Space orientation="vertical" style={{ width: '100%' }}>
      <Typography.Text>
        {above ? (
          <>
            <Tag color="purple">Manager approves</Tag> This loan is above {app.product.name}'s approval limit of {limit}: only a
            branch manager may approve or reject it.
          </>
        ) : (
          <>Within {app.product.name}'s approval limit of {limit}: another loan officer or a branch manager approves it.</>
        )}
      </Typography.Text>
      {app.recommended_by && (
        <Typography.Text type="secondary">
          Recommended by {app.recommended_by === me.id ? 'you' : staffName(app.recommended_by)}, who may not approve it.
        </Typography.Text>
      )}
      {acts.blocked === 'recommender' && (
        <Alert type="info" showIcon title="You recommended this loan, so someone else must approve or reject it." />
      )}
      {acts.blocked === 'above_limit' && (
        <Alert type="info" showIcon title="Above the approval limit: waiting for a branch manager." />
      )}
    </Space>
  )
}

function Customer({ app }: { app: LoanApplication }) {
  const { branchName } = useBranches()
  const customer = useQuery({ queryKey: ['customer', app.customer_id], queryFn: () => api.customer(app.customer_id) })
  const accounts = useQuery({ queryKey: ['accounts', app.customer_id], queryFn: () => api.customerAccounts(app.customer_id) })
  const c = customer.data?.customer
  return (
    <Card title="Customer" extra={<Link to={`/customers/${app.customer_id}`}>Open</Link>}>
      {customer.error && <Alert type="error" showIcon title={errorMessage(customer.error)} />}
      {c && (
        <Descriptions size="small" column={1} style={{ marginBottom: 16 }}>
          <Descriptions.Item label="Name">{fullName(c)}</Descriptions.Item>
          <Descriptions.Item label="Number">{c.customer_number}</Descriptions.Item>
          <Descriptions.Item label="Status"><StatusTag value={c.status} /></Descriptions.Item>
          {c.risk_rating && <Descriptions.Item label="Risk rating"><StatusTag value={c.risk_rating} /></Descriptions.Item>}
          <Descriptions.Item label="Occupation">{c.occupation || '—'}</Descriptions.Item>
          <Descriptions.Item label="Phone">{c.phone}</Descriptions.Item>
        </Descriptions>
      )}
      <Table<Account>
        rowKey="id"
        size="small"
        loading={accounts.isLoading}
        dataSource={accounts.data ?? []}
        pagination={false}
        columns={[
          {
            title: 'Account',
            render: (_, a) => (
              <>
                <Link to={`/accounts/${a.id}`}>{a.account_number}</Link>{' '}
                {a.id === app.repayment_account_id && <Tag color="blue">Repays the loan</Tag>}
              </>
            ),
          },
          { title: 'Product', render: (_, a) => a.product.name },
          { title: 'Branch', render: (_, a) => branchName(a.branch_id) },
          { title: 'Status', render: (_, a) => <StatusTag value={a.status} /> },
          { title: 'Balance', align: 'right', render: (_, a) => <Money amount={a.balance} currency={a.currency} /> },
        ]}
      />
    </Card>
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
    <Card title="Quote and schedule" extra={<Typography.Text type="secondary">If disbursed today</Typography.Text>}>
      {quote.isLoading && <Skeleton active />}
      {quote.error && <Alert type="error" showIcon title={errorMessage(quote.error)} />}
      {quote.data && (
        <>
          <Descriptions size="small" column={{ xs: 1, md: 2 }} style={{ marginBottom: 16 }}>
            <Descriptions.Item label="Monthly instalment"><Money amount={quote.data.instalment} currency={cur} /></Descriptions.Item>
            <Descriptions.Item label="Total interest"><Money amount={quote.data.total_interest} currency={cur} /></Descriptions.Item>
            <Descriptions.Item label={`Processing fee (${formatBps(app.product.processing_fee_bps)})`}>
              <Money amount={quote.data.fee} currency={cur} />
            </Descriptions.Item>
            <Descriptions.Item label="Total repaid"><Money amount={quote.data.total_repaid} currency={cur} /></Descriptions.Item>
            <Descriptions.Item label="Reaches the account"><Money amount={quote.data.net_disbursed} currency={cur} /></Descriptions.Item>
          </Descriptions>
          <QuoteSchedule schedule={quote.data.schedule} currency={cur} />
        </>
      )}
    </Card>
  )
}

/** One loan application: affordability, quote, customer, and the review buttons this person may use. */
export function LoanApplicationPage() {
  const { id = '' } = useParams()
  const me = useMe()
  const navigate = useNavigate()
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const { data: app, isLoading, error } = useQuery({ queryKey: ['loan-application', id], queryFn: () => api.loanApplication(id) })
  // One application comes without the customer's name (only lists carry it): it's read from the customer.
  const customerId = app?.customer_id ?? ''
  const customer = useQuery({ queryKey: ['customer', customerId], queryFn: () => api.customer(customerId), enabled: !!customerId })

  if (isLoading) return <Skeleton active />
  if (error || !app) return <Alert type="error" showIcon title={errorMessage(error)} />

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['loan-application', id] })
    void queryClient.invalidateQueries({ queryKey: ['loan-applications'] })
    void queryClient.invalidateQueries({ queryKey: ['customer-loans', app.customer_id] })
  }
  /** step runs a review step, refreshing whatever happens: a refusal often means the application moved on. */
  const step = (run: () => Promise<unknown>, done: string) =>
    run().then(
      () => {
        message.success(done)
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
    <p>
      {app.number}: {formatMoney(app.amount, cur)} over {app.term_months} months for {name}.
    </p>
  )

  return (
    <>
      <PageHeader
        title={
          <Space>
            <Button type="text" icon={<ArrowLeftOutlined />} aria-label="Back" onClick={() => navigate(`/loans/applications?status=${app.status}`)} />
            {app.number} <StatusTag value={app.status} />
          </Space>
        }
        subtitle={`${app.product.name} for ${name}`}
        extra={
          <Space wrap>
            {acts.recommend && (
              <ReasonButton label="Recommend" title="Recommend loan" okText="Recommend" required={false}
                buttonProps={{ type: 'primary' }} description={summary}
                onConfirm={(reason) => step(() => api.reviewLoan(app.id, 'recommend', reason), 'Recommended: waiting for approval')} />
            )}
            {acts.decline && (
              <ReasonButton label="Decline" title="Decline application" okText="Decline" danger description={summary}
                onConfirm={(reason) => step(() => api.reviewLoan(app.id, 'decline', reason), 'Declined: the customer is told why')} />
            )}
            {acts.approve && (
              <ReasonButton label="Approve" title="Approve loan" okText="Approve" required={false}
                buttonProps={{ type: 'primary' }} description={summary}
                onConfirm={(reason) => step(() => api.reviewLoan(app.id, 'approve', reason), 'Approved: ready to disburse')} />
            )}
            {acts.reject && (
              <ReasonButton label="Reject" title="Reject loan" okText="Reject" danger description={summary}
                onConfirm={(reason) => step(() => api.reviewLoan(app.id, 'reject', reason), 'Rejected: the customer is told why')} />
            )}
            {acts.disburse && (
              <Popconfirm
                title="Disburse this loan?"
                description={`${formatMoney(app.amount, cur)} less the processing fee goes to the repayment account.`}
                okText="Disburse"
                onConfirm={() =>
                  api.disburseLoan(app.id).then(
                    (loan) => {
                      message.success(loan.status === 'active' ? `Disbursed: ${loan.number}` : `Disbursing ${loan.number}…`)
                      refresh()
                      navigate(`/loans/${loan.id}`)
                    },
                    (err) => {
                      message.error(errorMessage(err))
                      refresh()
                    },
                  )
                }
              >
                <Button type="primary">Disburse</Button>
              </Popconfirm>
            )}
          </Space>
        }
      />
      {!app.affordable && (
        <Alert
          type="warning"
          showIcon
          style={{ marginBottom: 16 }}
          title={`With this loan, the customer's instalments would take ${pct ?? '?'}% of their monthly income, above the ${AFFORDABILITY_PERCENT}% the bank allows without a closer look.`}
        />
      )}
      <Row gutter={[16, 16]}>
        <Col xs={24} xl={14}>
          <Card title="Application">
            <Descriptions size="small" column={{ xs: 1, md: 2 }} bordered>
              <Descriptions.Item label="Customer">
                <Link to={`/customers/${app.customer_id}`}>{name}</Link> {number}
              </Descriptions.Item>
              <Descriptions.Item label="Product">{app.product.name}</Descriptions.Item>
              <Descriptions.Item label="Amount"><Money amount={app.amount} currency={cur} /></Descriptions.Item>
              <Descriptions.Item label="Term">{app.term_months} months</Descriptions.Item>
              <Descriptions.Item label="Rate">{formatBps(app.product.annual_rate_bps)} a year, reducing balance</Descriptions.Item>
              <Descriptions.Item label="Instalment"><Money amount={app.instalment} currency={cur} /></Descriptions.Item>
              <Descriptions.Item label="Monthly income"><Money amount={app.monthly_income} currency={cur} /></Descriptions.Item>
              <Descriptions.Item label="Existing instalments"><Money amount={app.existing_instalments} currency={cur} /></Descriptions.Item>
              <Descriptions.Item label="Affordability" span="filled"><AffordabilityTag app={app} /></Descriptions.Item>
              <Descriptions.Item label="Purpose" span="filled">{app.purpose || '—'}</Descriptions.Item>
            </Descriptions>
          </Card>
        </Col>
        <Col xs={24} xl={10}>
          <Card title="Review">
            <Rule app={app} />
            <div style={{ marginTop: 16 }}>
              <Review app={app} />
            </div>
          </Card>
        </Col>
        <Col xs={24} xl={14}>
          <QuoteCard app={app} />
        </Col>
        <Col xs={24} xl={10}>
          <Customer app={app} />
        </Col>
      </Row>
    </>
  )
}
