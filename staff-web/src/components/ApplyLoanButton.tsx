import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Controller, useForm, useWatch, type Control } from 'react-hook-form'
import { useNavigate } from 'react-router'
import { api } from '../api'
import type { Customer, LoanProduct } from '../api/types'
import { errorMessage, setServerErrors } from '../lib/errors'
import { fullName } from '../lib/format'
import { fieldProps } from '../lib/forms'
import { AFFORDABILITY_PERCENT, formatBps } from '../lib/loans'
import { formatMoney, parseMoney } from '../lib/money'
import { moneyCheck } from '../lib/moneyRules'
import { notify } from '../lib/notify'
import { Field, FormDialog } from './forms'
import { DetailList, ErrorAlert, Note, Spinner } from './kit'
import { Money } from './Money'
import { MoneyInput } from './MoneyInput'
import { Button } from './ui/button'
import { Input } from './ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './ui/select'
import { Textarea } from './ui/textarea'

interface Values {
  product_id: string
  amount: string
  term_months: string
  purpose: string
  monthly_income: string
  repayment_account_id: string
}

const blank: Values = { product_id: '', amount: '', term_months: '', purpose: '', monthly_income: '', repayment_account_id: '' }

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
  return (
    !!p &&
    amount !== null &&
    term != null &&
    amount >= p.min_amount &&
    amount <= p.max_amount &&
    term >= p.min_term_months &&
    term <= p.max_term_months
  )
}

/** termOf is a typed term in months, or null. */
function termOf(text: string): number | null {
  return /^\d+$/.test(text.trim()) ? Number(text.trim()) : null
}

function LiveQuote({
  product,
  amount,
  term,
  income,
  existing,
}: {
  product?: LoanProduct
  amount: number | null
  term: number | null
  income: number | null
  existing: number
}) {
  // Debounced as text: a new object each render would never settle.
  const settled = useDebounced(JSON.stringify([product?.id ?? null, amount, term]), 300)
  const [keyProduct, keyAmount, keyTerm] = JSON.parse(settled) as [string | null, number | null, number | null]
  const key = { product: keyProduct, amount: keyAmount, term: keyTerm }
  const ready = inRange(product, key.amount, key.term) && key.product === product?.id
  const quote = useQuery({
    queryKey: ['loan-quote', key.product, key.amount, key.term],
    queryFn: () => api.loanQuote(key.product!, key.amount!, key.term!),
    enabled: ready,
  })
  if (!product) return <p className="m-0 text-muted-foreground">Choose a product to see a quote.</p>
  if (!ready) {
    return (
      <p className="m-0 text-muted-foreground">
        {product.name}: {formatMoney(product.min_amount, product.currency)} to {formatMoney(product.max_amount, product.currency)}, over{' '}
        {product.min_term_months} to {product.max_term_months} months, at {formatBps(product.annual_rate_bps)} a year.
      </p>
    )
  }
  if (quote.isLoading) return <Spinner label="Working out the quote" />
  if (quote.error) return <ErrorAlert error={quote.error} />
  const q = quote.data
  if (!q) return null
  const cur = product.currency
  const share = income && income > 0 ? Math.round(((q.instalment + existing) * 100) / income) : null
  return (
    <div className="grid gap-3">
      <div className="glow rounded-md p-4">
        <div className="text-[13px] font-medium text-muted-foreground">Monthly instalment</div>
        <div className="text-[28px] leading-tight font-light tabular">
          <Money amount={q.instalment} currency={cur} />
        </div>
      </div>
      <DetailList
        columns={1}
        items={[
          { label: 'Total interest', children: <Money amount={q.total_interest} currency={cur} /> },
          { label: 'Total repaid', children: <Money amount={q.total_repaid} currency={cur} /> },
          { label: `Processing fee (${formatBps(product.processing_fee_bps)})`, children: <Money amount={q.fee} currency={cur} /> },
          { label: 'Reaches the account', children: <Money amount={q.net_disbursed} currency={cur} /> },
          {
            label: 'Approved by',
            children: q.amount > product.approval_limit ? 'A branch manager (above the approval limit)' : 'Another loan officer or a manager',
          },
        ]}
      />
      {share !== null && (
        <Note
          tone={share > AFFORDABILITY_PERCENT ? 'wait' : 'good'}
          title={`Instalments would take ${share}% of monthly income${existing > 0 ? ', with the loans they already have' : ''}.`}
        >
          {share > AFFORDABILITY_PERCENT ? `Above ${AFFORDABILITY_PERCENT}%: the application is flagged for review, not refused.` : undefined}
        </Note>
      )}
    </div>
  )
}

/** MoneyField is a MoneyInput under react-hook-form, in its Field. */
function MoneyField({
  control,
  name,
  label,
  currency,
  validate,
}: {
  control: Control<Values>
  name: 'amount' | 'monthly_income'
  label: string
  currency: string
  validate: (v: string) => true | string
}) {
  const id = `loan-${name}`
  return (
    <Controller
      control={control}
      name={name}
      rules={{ validate }}
      render={({ field, fieldState }) => (
        <Field id={id} label={label} error={fieldState.error?.message}>
          <MoneyInput
            id={id}
            currency={currency}
            value={field.value}
            onChange={field.onChange}
            onBlur={field.onBlur}
            invalid={!!fieldState.error}
            describedBy={fieldState.error ? `${id}-error` : undefined}
          />
        </Field>
      )}
    />
  )
}

/** ApplyLoanButton is a loan officer applying for a loan at the branch, for a customer in front of them. */
export function ApplyLoanButton({ customer }: { customer: Customer }) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const { control, register, handleSubmit, reset, setError, getValues, formState } = useForm<Values>({ defaultValues: blank })
  const products = useQuery({ queryKey: ['loan-products'], queryFn: api.loanProducts, enabled: open, staleTime: 5 * 60_000 })
  const accounts = useQuery({ queryKey: ['accounts', customer.id], queryFn: () => api.customerAccounts(customer.id), enabled: open })
  const loans = useQuery({ queryKey: ['customer-loans', customer.id], queryFn: () => api.customerLoans(customer.id), enabled: open })
  const values = useWatch({ control })
  const product = products.data?.find((p) => p.id === values.product_id)
  // Validators look the product up when they run, not from this render.
  const chosen = () => products.data?.find((p) => p.id === getValues('product_id'))
  const cur = product?.currency ?? 'TZS'
  const amount = values.amount ? parseMoney(values.amount, cur) : null
  const income = values.monthly_income ? parseMoney(values.monthly_income, cur) : null
  const term = termOf(values.term_months ?? '')
  const existing = (loans.data?.loans ?? []).filter((l) => l.status === 'active').reduce((sum, l) => sum + l.instalment, 0)
  const repayable = (accounts.data ?? []).filter((a) => a.status === 'active' && a.currency === cur)
  const errors = formState.errors

  const apply = useMutation({
    mutationFn: (v: Values) =>
      api.applyForCustomer(customer.id, {
        product_id: v.product_id,
        amount: parseMoney(v.amount, cur)!,
        term_months: termOf(v.term_months)!,
        purpose: v.purpose.trim(),
        monthly_income: parseMoney(v.monthly_income, cur)!,
        repayment_account_id: v.repayment_account_id,
      }),
    onSuccess: (app) => {
      notify.success(`Applied: ${app.number}${app.affordable ? '' : ' (flagged: over the affordability limit)'}`)
      void queryClient.invalidateQueries({ queryKey: ['customer-loans', customer.id] })
      void queryClient.invalidateQueries({ queryKey: ['loan-applications'] })
      setOpen(false)
      navigate(`/loans/applications/${app.id}`)
    },
    onError: (err) => {
      const placed = setServerErrors(
        setError,
        ['product_id', 'amount', 'term_months', 'purpose', 'monthly_income', 'repayment_account_id'] as const,
        err,
        {},
        (field, code) => {
          if (field === 'amount' && code === 'out_of_range' && product) {
            return `Between ${formatMoney(product.min_amount, cur)} and ${formatMoney(product.max_amount, cur)} for ${product.name}`
          }
          if (field === 'term_months' && code === 'out_of_range' && product) {
            return `Between ${product.min_term_months} and ${product.max_term_months} months for ${product.name}`
          }
          return undefined
        },
      )
      if (!placed) notify.error(errorMessage(err))
    },
  })

  const checkAmount = (value: string) => {
    const base = moneyCheck(cur)(value)
    if (base !== true) return base
    const p = chosen()
    const minor = parseMoney(value, cur)
    if (p && minor !== null && (minor < p.min_amount || minor > p.max_amount)) {
      return `Between ${formatMoney(p.min_amount, cur)} and ${formatMoney(p.max_amount, cur)}`
    }
    return true
  }
  const checkTerm = (value: string) => {
    if (!value.trim()) return 'Enter a term'
    const n = termOf(value)
    if (n === null || n < 1 || n > 600) return 'Enter a whole number of months'
    const p = chosen()
    if (p && (n < p.min_term_months || n > p.max_term_months)) return `Between ${p.min_term_months} and ${p.max_term_months} months`
    return true
  }

  return (
    <>
      <Button
        onClick={() => {
          reset(blank)
          setOpen(true)
        }}
      >
        Apply for a loan
      </Button>
      <FormDialog
        open={open}
        onOpenChange={setOpen}
        wide
        title={`Loan application for ${fullName(customer)}`}
        description="Applied at the branch: it goes into the queue as submitted, for a loan officer to recommend."
        okText="Submit application"
        busy={apply.isPending}
        onSubmit={handleSubmit((v) => apply.mutate(v))}
      >
        <div className="grid gap-6 md:grid-cols-2">
          <div className="grid content-start gap-4">
            <Controller
              control={control}
              name="product_id"
              rules={{ required: 'Choose a product' }}
              render={({ field, fieldState }) => (
                <Field id="loan-product" label="Product" error={fieldState.error?.message}>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <SelectTrigger id="loan-product" className="w-full" aria-invalid={fieldState.error ? true : undefined}>
                      <SelectValue placeholder={products.isLoading ? 'Loading products…' : 'Choose a product'} />
                    </SelectTrigger>
                    <SelectContent>
                      {(products.data ?? []).map((p) => (
                        <SelectItem key={p.id} value={p.id}>{`${p.name} (${formatBps(p.annual_rate_bps)})`}</SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
              )}
            />
            <MoneyField control={control} name="amount" label="Amount" currency={cur} validate={checkAmount} />
            <Field id="loan-term" label="Term (months)" error={errors.term_months?.message}>
              <Input inputMode="numeric" {...fieldProps('loan-term', errors.term_months?.message)} {...register('term_months', { validate: checkTerm })} />
            </Field>
            <MoneyField control={control} name="monthly_income" label="Monthly income" currency={cur} validate={moneyCheck(cur)} />
            <Controller
              control={control}
              name="repayment_account_id"
              rules={{ required: 'Choose the account the instalments come from' }}
              render={({ field, fieldState }) => (
                <Field
                  id="loan-account"
                  label="Repaid from"
                  error={fieldState.error?.message}
                  hint={accounts.data && repayable.length === 0 ? `The customer has no active ${cur} account: open one first.` : undefined}
                >
                  <Select value={field.value} onValueChange={field.onChange}>
                    <SelectTrigger id="loan-account" className="w-full" aria-invalid={fieldState.error ? true : undefined}>
                      <SelectValue placeholder={accounts.isLoading ? 'Loading accounts…' : 'Choose an account'} />
                    </SelectTrigger>
                    <SelectContent>
                      {repayable.map((a) => (
                        <SelectItem key={a.id} value={a.id}>{`${a.account_number} · ${a.product.name}`}</SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
              )}
            />
            <Field id="loan-purpose" label="Purpose" error={errors.purpose?.message}>
              <Textarea
                rows={2}
                maxLength={300}
                {...fieldProps('loan-purpose', errors.purpose?.message)}
                {...register('purpose', { validate: (v) => v.trim() !== '' || 'Say what the loan is for' })}
              />
            </Field>
          </div>
          <div className="grid content-start gap-3">
            <h3 className="m-0 text-base font-semibold">Quote</h3>
            <LiveQuote product={product} amount={amount} term={term} income={income} existing={existing} />
          </div>
        </div>
      </FormDialog>
    </>
  )
}
