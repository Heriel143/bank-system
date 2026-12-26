import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, App, Button, Col, Descriptions, Form, Input, InputNumber, Modal, Row, Select, Spin, Typography } from 'antd'
import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router'
import { api } from '../api'
import type { Customer, LoanProduct } from '../api/types'
import { applyFieldErrors, errorMessage } from '../lib/errors'
import { fullName } from '../lib/format'
import { AFFORDABILITY_PERCENT, formatBps } from '../lib/loans'
import { formatMoney, parseMoney } from '../lib/money'
import { moneyRules } from '../lib/moneyRules'
import { Money } from './Money'
import { MoneyInput } from './MoneyInput'

interface Values {
  product_id?: string
  amount?: string
  term_months?: number
  purpose?: string
  monthly_income?: string
  repayment_account_id?: string
}

/** useDebounced is value, once it has stopped changing for ms. */
function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return v
}

/** inRange says whether amount and term fit the product, so a quote is worth asking for. */
function inRange(p: LoanProduct | undefined, amount: number | null, term?: number | null): boolean {
  return !!p && amount !== null && term != null && amount >= p.min_amount && amount <= p.max_amount &&
    term >= p.min_term_months && term <= p.max_term_months
}

function LiveQuote({ product, amount, term, income, existing }: {
  product?: LoanProduct
  amount: number | null
  term?: number | null
  income: number | null
  existing: number
}) {
  // Debounced as text: a new object each render would never settle.
  const settled = useDebounced(JSON.stringify([product?.id ?? null, amount, term ?? null]), 300)
  const [keyProduct, keyAmount, keyTerm] = JSON.parse(settled) as [string | null, number | null, number | null]
  const key = { product: keyProduct, amount: keyAmount, term: keyTerm }
  const ready = inRange(product, key.amount, key.term) && key.product === product?.id
  const quote = useQuery({
    queryKey: ['loan-quote', key.product, key.amount, key.term],
    queryFn: () => api.loanQuote(key.product!, key.amount!, key.term!),
    enabled: ready,
  })
  if (!product) return <Typography.Text type="secondary">Choose a product to see a quote.</Typography.Text>
  if (!ready) {
    return (
      <Typography.Text type="secondary">
        {product.name}: {formatMoney(product.min_amount, product.currency)} to {formatMoney(product.max_amount, product.currency)},
        over {product.min_term_months} to {product.max_term_months} months, at {formatBps(product.annual_rate_bps)} a year.
      </Typography.Text>
    )
  }
  if (quote.isLoading) return <Spin />
  if (quote.error) return <Alert type="error" showIcon title={errorMessage(quote.error)} />
  const q = quote.data
  if (!q) return null
  const cur = product.currency
  const share = income && income > 0 ? Math.round(((q.instalment + existing) * 100) / income) : null
  return (
    <>
      <Descriptions size="small" column={1} bordered>
        <Descriptions.Item label="Monthly instalment"><b><Money amount={q.instalment} currency={cur} /></b></Descriptions.Item>
        <Descriptions.Item label="Total interest"><Money amount={q.total_interest} currency={cur} /></Descriptions.Item>
        <Descriptions.Item label="Total repaid"><Money amount={q.total_repaid} currency={cur} /></Descriptions.Item>
        <Descriptions.Item label={`Processing fee (${formatBps(product.processing_fee_bps)})`}><Money amount={q.fee} currency={cur} /></Descriptions.Item>
        <Descriptions.Item label="Reaches the account"><Money amount={q.net_disbursed} currency={cur} /></Descriptions.Item>
        <Descriptions.Item label="Approved by">
          {q.amount > product.approval_limit ? 'A branch manager (above the approval limit)' : 'Another loan officer or a manager'}
        </Descriptions.Item>
      </Descriptions>
      {share !== null && (
        <Alert
          style={{ marginTop: 12 }}
          type={share > AFFORDABILITY_PERCENT ? 'warning' : 'success'}
          showIcon
          title={`Instalments would take ${share}% of monthly income${existing > 0 ? ', with the loans they already have' : ''}.`}
          description={share > AFFORDABILITY_PERCENT ? `Above ${AFFORDABILITY_PERCENT}%: the application is flagged for review, not refused.` : undefined}
        />
      )}
    </>
  )
}

/** ApplyLoanButton is a loan officer applying for a loan at the branch, for a customer in front of them. */
export function ApplyLoanButton({ customer }: { customer: Customer }) {
  const { message } = App.useApp()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [form] = Form.useForm<Values>()
  const products = useQuery({ queryKey: ['loan-products'], queryFn: api.loanProducts, enabled: open, staleTime: 5 * 60_000 })
  const accounts = useQuery({ queryKey: ['accounts', customer.id], queryFn: () => api.customerAccounts(customer.id), enabled: open })
  const loans = useQuery({ queryKey: ['customer-loans', customer.id], queryFn: () => api.customerLoans(customer.id), enabled: open })
  const values = Form.useWatch([], form) ?? {}
  const product = products.data?.find((p) => p.id === values.product_id)
  // Validators run when the product changes, before this render's product: they look it up then.
  const chosen = () => products.data?.find((p) => p.id === form.getFieldValue('product_id'))
  const cur = product?.currency ?? 'TZS'
  const amount = values.amount ? parseMoney(values.amount, cur) : null
  const income = values.monthly_income ? parseMoney(values.monthly_income, cur) : null
  const existing = (loans.data?.loans ?? []).filter((l) => l.status === 'active').reduce((sum, l) => sum + l.instalment, 0)
  const repayable = (accounts.data ?? []).filter((a) => a.status === 'active' && a.currency === cur)

  const apply = useMutation({
    mutationFn: (v: Required<Values>) =>
      api.applyForCustomer(customer.id, {
        product_id: v.product_id,
        amount: parseMoney(v.amount, cur)!,
        term_months: v.term_months,
        purpose: v.purpose.trim(),
        monthly_income: parseMoney(v.monthly_income, cur)!,
        repayment_account_id: v.repayment_account_id,
      }),
    onSuccess: (app) => {
      message.success(`Applied: ${app.number}${app.affordable ? '' : ' (flagged: over the affordability limit)'}`)
      void queryClient.invalidateQueries({ queryKey: ['customer-loans', customer.id] })
      void queryClient.invalidateQueries({ queryKey: ['loan-applications'] })
      setOpen(false)
      navigate(`/loans/applications/${app.id}`)
    },
    onError: (err) => {
      const placed = applyFieldErrors(form, err, {}, (field, code) => {
        if (field === 'amount' && code === 'out_of_range' && product) {
          return `Between ${formatMoney(product.min_amount, cur)} and ${formatMoney(product.max_amount, cur)} for ${product.name}`
        }
        if (field === 'term_months' && code === 'out_of_range' && product) {
          return `Between ${product.min_term_months} and ${product.max_term_months} months for ${product.name}`
        }
        return undefined
      })
      if (!placed) message.error(errorMessage(err))
    },
  })

  return (
    <>
      <Button type="primary" onClick={() => setOpen(true)}>Apply for a loan</Button>
      <Modal
        open={open}
        width={880}
        title={`Loan application for ${fullName(customer)}`}
        okText="Submit application"
        okButtonProps={{ loading: apply.isPending }}
        onOk={() => form.submit()}
        onCancel={() => setOpen(false)}
        destroyOnHidden
      >
        <Typography.Paragraph type="secondary">
          Applied at the branch: it goes into the queue as submitted, for a loan officer to recommend.
        </Typography.Paragraph>
        <Row gutter={24}>
          <Col xs={24} md={12}>
            <Form form={form} layout="vertical" preserve={false} onFinish={(v) => apply.mutate(v as Required<Values>)}>
              <Form.Item name="product_id" label="Product" rules={[{ required: true, message: 'Choose a product' }]}>
                <Select
                  loading={products.isLoading}
                  options={(products.data ?? []).map((p) => ({
                    value: p.id,
                    label: `${p.name} (${formatBps(p.annual_rate_bps)})`,
                  }))}
                />
              </Form.Item>
              <Form.Item
                name="amount"
                label="Amount"
                dependencies={['product_id']}
                rules={[
                  ...(moneyRules(cur) ?? []),
                  {
                    validator: (_, value: string) => {
                      const product = chosen()
                      const minor = value ? parseMoney(value, cur) : null
                      if (!product || minor === null) return Promise.resolve()
                      if (minor < product.min_amount || minor > product.max_amount) {
                        return Promise.reject(
                          new Error(`Between ${formatMoney(product.min_amount, cur)} and ${formatMoney(product.max_amount, cur)}`),
                        )
                      }
                      return Promise.resolve()
                    },
                  },
                ]}
              >
                <MoneyInput currency={cur} />
              </Form.Item>
              <Form.Item
                name="term_months"
                label="Term (months)"
                dependencies={['product_id']}
                rules={[
                  { required: true, message: 'Enter a term' },
                  {
                    validator: (_, value?: number) => {
                      const product = chosen()
                      if (!product || value == null) return Promise.resolve()
                      if (value < product.min_term_months || value > product.max_term_months) {
                        return Promise.reject(new Error(`Between ${product.min_term_months} and ${product.max_term_months} months`))
                      }
                      return Promise.resolve()
                    },
                  },
                ]}
              >
                <InputNumber min={1} max={600} precision={0} style={{ width: '100%' }} />
              </Form.Item>
              <Form.Item name="monthly_income" label="Monthly income" rules={moneyRules(cur)}>
                <MoneyInput currency={cur} />
              </Form.Item>
              <Form.Item
                name="repayment_account_id"
                label="Repaid from"
                dependencies={['product_id']}
                rules={[{ required: true, message: 'Choose the account the instalments come from' }]}
                extra={accounts.data && repayable.length === 0 ? `The customer has no active ${cur} account: open one first.` : undefined}
              >
                <Select
                  loading={accounts.isLoading}
                  options={repayable.map((a) => ({ value: a.id, label: `${a.account_number} · ${a.product.name}` }))}
                />
              </Form.Item>
              <Form.Item name="purpose" label="Purpose" rules={[{ required: true, whitespace: true, message: 'Say what the loan is for' }]}>
                <Input.TextArea rows={2} maxLength={300} />
              </Form.Item>
            </Form>
          </Col>
          <Col xs={24} md={12}>
            <Typography.Title level={5}>Quote</Typography.Title>
            <LiveQuote product={product} amount={amount} term={values.term_months} income={income} existing={existing} />
          </Col>
        </Row>
      </Modal>
    </>
  )
}
