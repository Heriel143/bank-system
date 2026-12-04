import { ArrowLeftOutlined } from '@ant-design/icons'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Descriptions,
  Form,
  Modal,
  Popconfirm,
  Row,
  Skeleton,
  Space,
  Statistic,
  Typography,
} from 'antd'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '../api'
import type { Loan, Payoff } from '../api/types'
import { useCan } from '../auth/context'
import { ClassTag, InstalmentTable, PostingsTable } from '../components/LoanBits'
import { Money } from '../components/Money'
import { MoneyInput } from '../components/MoneyInput'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { StatusTag } from '../components/StatusTag'
import { errorMessage } from '../lib/errors'
import { formatDate, formatDateTime, fullName } from '../lib/format'
import { useBranches, useStaffNames } from '../lib/hooks'
import { classInfo, formatBps } from '../lib/loans'
import { formatMoney, parseMoney } from '../lib/money'
import { moneyRules } from '../lib/moneyRules'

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
  const { message } = App.useApp()
  const refresh = useRefreshLoan(loan)
  const [open, setOpen] = useState(false)
  const [form] = Form.useForm<{ amount: string }>()
  const cur = loan.product.currency
  const due = loan.overdue > 0 ? loan.overdue : (loan.next_due?.owed ?? 0)
  const repay = useMutation({
    mutationFn: (amount: number) => api.repayLoan(loan.id, amount),
    onSuccess: ({ pending, repayment }) => {
      if (repayment.status === 'failed') {
        message.error(`The repayment failed: ${repayment.failure_reason ?? 'unknown reason'}`)
      } else if (pending) {
        message.info(`Taking ${formatMoney(repayment.amount, cur)}: it posts in a moment`)
      } else {
        message.success(`Repaid ${formatMoney(repayment.amount, cur)}`)
      }
      setOpen(false)
      refresh()
    },
    onError: (err) => {
      message.error(errorMessage(err))
      refresh()
    },
  })
  const fill = (minor: number) => form.setFieldsValue({ amount: formatMoney(minor, cur).replace(/^\S+ /, '') })

  return (
    <>
      <Button type="primary" onClick={() => setOpen(true)}>Take repayment</Button>
      <Modal
        open={open}
        title={`Cash repayment for ${loan.number}`}
        okText="Take repayment"
        okButtonProps={{ loading: repay.isPending }}
        onOk={() => form.submit()}
        onCancel={() => setOpen(false)}
        destroyOnHidden
      >
        <Typography.Paragraph type="secondary">
          The customer pays cash at your counter; it goes into your open {cur} till. Beyond what's due lowers every
          instalment to come.
        </Typography.Paragraph>
        <Descriptions size="small" column={1} style={{ marginBottom: 12 }}>
          {loan.overdue > 0 && <Descriptions.Item label="Overdue now"><Money amount={loan.overdue} currency={cur} /></Descriptions.Item>}
          {loan.next_due && (
            <Descriptions.Item label={`Next instalment (${formatDate(loan.next_due.due_date)})`}>
              <Money amount={loan.next_due.owed} currency={cur} />
            </Descriptions.Item>
          )}
          {payoff && <Descriptions.Item label="Clears the loan today"><Money amount={payoff.amount} currency={cur} /></Descriptions.Item>}
        </Descriptions>
        <Form
          form={form}
          layout="vertical"
          preserve={false}
          onFinish={(v) => repay.mutate(parseMoney(v.amount, cur)!)}
        >
          <Form.Item
            name="amount"
            label="Amount received"
            rules={[
              ...(moneyRules(cur) ?? []),
              {
                validator: (_, value: string) => {
                  const minor = value ? parseMoney(value, cur) : null
                  if (payoff && minor !== null && minor > payoff.amount) {
                    return Promise.reject(new Error(`No more than the payoff, ${formatMoney(payoff.amount, cur)}`))
                  }
                  return Promise.resolve()
                },
              },
            ]}
          >
            <MoneyInput currency={cur} autoFocus />
          </Form.Item>
          <Space wrap>
            {due > 0 && <Button size="small" onClick={() => fill(due)}>{loan.overdue > 0 ? 'Overdue' : 'Next instalment'}</Button>}
            {payoff && payoff.amount > 0 && <Button size="small" onClick={() => fill(payoff.amount)}>Pay off in full</Button>}
          </Space>
        </Form>
      </Modal>
    </>
  )
}

/** WriteOff is a loss loan's write-off: a branch manager proposes, an admin confirms. */
function WriteOff({ loan }: { loan: Loan }) {
  const { message } = App.useApp()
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
    <Alert
      type={proposed ? 'warning' : 'info'}
      showIcon
      style={{ marginBottom: 16 }}
      title={
        proposed
          ? `Write-off proposed by ${staffName(loan.write_off_proposed_by)}: waiting for an admin to confirm it.`
          : 'This loan is classed as loss (over 360 days behind): a branch manager may propose writing it off.'
      }
      description={`Writing off takes ${formatMoney(loan.outstanding, cur)} off the books against the loan loss allowance. The customer still owes it.`}
      action={
        proposed && canConfirm ? (
          <Popconfirm
            title="Confirm the write-off?"
            description="This can't be undone."
            okText="Write off"
            okButtonProps={{ danger: true }}
            onConfirm={() =>
              api.confirmWriteOff(loan.id).then(() => {
                message.success(`${loan.number} written off`)
                refresh()
              }, (err) => {
                message.error(errorMessage(err))
                refresh()
              })
            }
          >
            <Button danger>Confirm write-off</Button>
          </Popconfirm>
        ) : !proposed && canPropose ? (
          <ReasonButton
            label="Propose write-off"
            title="Propose write-off"
            danger
            description={<p>An admin must confirm it before {loan.number} leaves the books.</p>}
            onConfirm={(reason) =>
              api.proposeWriteOff(loan.id, reason).then(() => {
                message.success('Proposed: waiting for an admin')
                refresh()
              }, fail)
            }
          />
        ) : undefined
      }
    />
  )
}

function PayoffCard({ loan, payoff, error }: { loan: Loan; payoff?: Payoff; error: unknown }) {
  const cur = loan.product.currency
  return (
    <Card title="Payoff" extra={payoff && <Typography.Text type="secondary">As of {formatDate(payoff.as_of)}</Typography.Text>}>
      {error ? <Alert type="error" showIcon title={errorMessage(error)} /> : null}
      {payoff && (
        <Descriptions size="small" column={1}>
          <Descriptions.Item label="Overdue"><Money amount={payoff.overdue} currency={cur} /></Descriptions.Item>
          <Descriptions.Item label="Principal not yet due"><Money amount={payoff.principal_outstanding} currency={cur} /></Descriptions.Item>
          <Descriptions.Item label="Interest since the last due date"><Money amount={payoff.accrued_interest} currency={cur} /></Descriptions.Item>
          <Descriptions.Item label={<b>Clears the loan</b>}><b><Money amount={payoff.amount} currency={cur} /></b></Descriptions.Item>
        </Descriptions>
      )}
    </Card>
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

  if (isLoading) return <Skeleton active />
  if (error || !loan) return <Alert type="error" showIcon title={errorMessage(error)} />
  const cur = loan.product.currency
  const behind = loan.days_in_arrears > 0

  return (
    <>
      <PageHeader
        title={
          <Space>
            <Button type="text" icon={<ArrowLeftOutlined />} aria-label="Back" onClick={() => navigate('/loans')} />
            {loan.number} <StatusTag value={loan.status} /> <ClassTag value={loan.classification} />
          </Space>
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
      {loan.status === 'disbursing' && (
        <Alert type="info" showIcon style={{ marginBottom: 16 }} title="The disbursement is on its way to the ledger. Refresh in a moment." />
      )}
      <Card style={{ marginBottom: 16 }}>
        <Row gutter={[16, 16]}>
          <Col xs={12} md={6} xl={4}><Statistic title="Outstanding" value={formatMoney(loan.outstanding, cur)} /></Col>
          <Col xs={12} md={6} xl={4}><Statistic title="Principal left" value={formatMoney(loan.principal_outstanding, cur)} /></Col>
          <Col xs={12} md={6} xl={4}>
            <Statistic title="Overdue" value={formatMoney(loan.overdue, cur)} styles={{ content: loan.overdue > 0 ? { color: '#cf1322' } : undefined }} />
          </Col>
          <Col xs={12} md={6} xl={4}>
            <Statistic title="Days in arrears" value={loan.days_in_arrears} styles={{ content: behind ? { color: '#cf1322' } : undefined }} />
          </Col>
          <Col xs={12} md={6} xl={4}>
            <Statistic title="Classification" value={classInfo(loan.classification).label} />
            <Typography.Text type="secondary">{classInfo(loan.classification).days}</Typography.Text>
          </Col>
          <Col xs={12} md={6} xl={4}>
            <Statistic
              title={loan.next_due ? `Next due ${formatDate(loan.next_due.due_date)}` : 'Next due'}
              value={loan.next_due ? formatMoney(loan.next_due.owed, cur) : '—'}
            />
          </Col>
        </Row>
      </Card>
      <Row gutter={[16, 16]}>
        <Col xs={24} xl={14}>
          <Card title="Loan">
            <Descriptions size="small" bordered column={{ xs: 1, md: 2 }}>
              <Descriptions.Item label="Principal"><Money amount={loan.principal} currency={cur} /></Descriptions.Item>
              <Descriptions.Item label="Processing fee"><Money amount={loan.fee} currency={cur} /></Descriptions.Item>
              <Descriptions.Item label="Rate">{formatBps(loan.annual_rate_bps)} a year</Descriptions.Item>
              <Descriptions.Item label="Term">{loan.term_months} months</Descriptions.Item>
              <Descriptions.Item label="Instalment"><Money amount={loan.instalment} currency={cur} /></Descriptions.Item>
              <Descriptions.Item label="Late penalty">
                {formatBps(loan.product.penalty_bps)} a month after {loan.product.grace_days} days' grace
              </Descriptions.Item>
              <Descriptions.Item label="Repaid from">
                <Link to={`/accounts/${loan.repayment_account_id}`}>{account.data?.account_number ?? 'Account'}</Link>
              </Descriptions.Item>
              <Descriptions.Item label="Branch">{branchName(loan.branch_id)}</Descriptions.Item>
              <Descriptions.Item label="Disbursed">{formatDateTime(loan.disbursed_at)}</Descriptions.Item>
              {canSeeApplications && (
                <Descriptions.Item label="Application">
                  <Link to={`/loans/applications/${loan.application_id}`}>Open</Link>
                </Descriptions.Item>
              )}
              {loan.closed_at && <Descriptions.Item label="Closed">{formatDateTime(loan.closed_at)}</Descriptions.Item>}
              {loan.written_off_at && <Descriptions.Item label="Written off">{formatDateTime(loan.written_off_at)}</Descriptions.Item>}
            </Descriptions>
          </Card>
        </Col>
        <Col xs={24} xl={10}>
          {active ? (
            <PayoffCard loan={loan} payoff={payoff.data} error={payoff.error} />
          ) : (
            <Card title="Payoff"><Typography.Text type="secondary">Nothing to pay off: the loan is {loan.status.replace('_', ' ')}.</Typography.Text></Card>
          )}
        </Col>
        <Col xs={24}>
          <Card title="Schedule">
            <InstalmentTable schedule={loan.schedule ?? []} currency={cur} />
          </Card>
        </Col>
        <Col xs={24}>
          <Card title="Postings">
            <PostingsTable postings={loan.postings ?? []} currency={cur} />
          </Card>
        </Col>
      </Row>
    </>
  )
}
