import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Lock, Plus, Search } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { Controller, useForm, useWatch } from 'react-hook-form'
import { Link } from 'react-router'
import { api, type CashResult } from '../api'
import { ApiError } from '../api/client'
import type { Account, CashTransaction, Till } from '../api/types'
import { ClosedTills } from '../components/ClosedTills'
import { DataTable } from '../components/DataTable'
import { Field, FormDialog } from '../components/forms'
import { DetailList, ErrorAlert, LoadingButton, Note, Panel } from '../components/kit'
import { Money } from '../components/Money'
import { MoneyInput } from '../components/MoneyInput'
import { PageHeader } from '../components/PageHeader'
import { StatusTag } from '../components/StatusTag'
import { Button } from '../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '../components/ui/dialog'
import { Input } from '../components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../components/ui/select'
import { ToggleGroup, ToggleGroupItem } from '../components/ui/toggle-group'
import { errorMessage, setServerErrors } from '../lib/errors'
import { formatDateTime, label } from '../lib/format'
import { fieldProps } from '../lib/forms'
import { formatMoney, parseMoney } from '../lib/money'
import { moneyCheck } from '../lib/moneyRules'
import { notify } from '../lib/notify'

const currencies = ['TZS', 'USD']

function useRefreshTeller() {
  const queryClient = useQueryClient()
  return () => {
    void queryClient.invalidateQueries({ queryKey: ['tills'] })
    void queryClient.invalidateQueries({ queryKey: ['till'] })
    void queryClient.invalidateQueries({ queryKey: ['dashboard'] })
  }
}

interface MoveValues {
  amount: string
  note: string
}

/** TillMoveButton asks the vault for a float, or returns cash to it. */
function TillMoveButton({ till, kind }: { till: Till; kind: 'float' | 'return' }) {
  const refresh = useRefreshTeller()
  const [open, setOpen] = useState(false)
  const { control, register, handleSubmit, reset, setError, formState } = useForm<MoveValues>({
    defaultValues: { amount: '', note: '' },
  })
  const move = useMutation({
    mutationFn: (v: MoveValues) => {
      const amount = parseMoney(v.amount, till.currency)!
      return kind === 'float' ? api.requestFloat(till.currency, amount, v.note) : api.returnCash(till.currency, amount, v.note)
    },
    onSuccess: (ct) => {
      setOpen(false)
      refresh()
      notify.success(
        ct.status === 'pending_approval'
          ? `${label(ct.kind)} of ${formatMoney(ct.amount, ct.currency)} sent to the branch manager for approval`
          : `${label(ct.kind)} of ${formatMoney(ct.amount, ct.currency)}: ${label(ct.status)}`,
      )
    },
    onError: (err) => !setServerErrors(setError, ['amount', 'note'] as const, err) && notify.error(errorMessage(err)),
  })
  const idp = `${kind}-${till.id}`
  return (
    <>
      <Button
        variant="outline"
        onClick={() => {
          reset()
          setOpen(true)
        }}
      >
        {kind === 'float' ? <ArrowDown aria-hidden="true" /> : <ArrowUp aria-hidden="true" />}
        {kind === 'float' ? 'Request float' : 'Return cash'}
      </Button>
      <FormDialog
        open={open}
        onOpenChange={setOpen}
        title={kind === 'float' ? 'Request a float from the vault' : 'Return cash to the vault'}
        okText="Send for approval"
        busy={move.isPending}
        onSubmit={handleSubmit((v) => move.mutate(v))}
      >
        <Field id={`${idp}-amount`} label="Amount" error={formState.errors.amount?.message}>
          <Controller
            control={control}
            name="amount"
            rules={{ validate: moneyCheck(till.currency) }}
            render={({ field, fieldState }) => (
              <MoneyInput
                id={`${idp}-amount`}
                currency={till.currency}
                autoFocus
                value={field.value}
                onChange={field.onChange}
                onBlur={field.onBlur}
                invalid={!!fieldState.error}
                describedBy={fieldState.error ? `${idp}-amount-error` : undefined}
              />
            )}
          />
        </Field>
        <Field id={`${idp}-note`} label="Note" error={formState.errors.note?.message}>
          <Input maxLength={500} placeholder={kind === 'float' ? 'Morning float' : 'End of day'} {...fieldProps(`${idp}-note`)} {...register('note')} />
        </Field>
      </FormDialog>
    </>
  )
}

/** CloseTillButton counts the drawer and closes the till, showing any variance. */
function CloseTillButton({ till }: { till: Till }) {
  const refresh = useRefreshTeller()
  const [open, setOpen] = useState(false)
  const [closed, setClosed] = useState<Till | null>(null)
  const { control, handleSubmit, reset, setError, formState } = useForm<{ counted: string }>({ defaultValues: { counted: '' } })
  const counted = useWatch({ control, name: 'counted' })
  const countedMinor = counted ? parseMoney(counted, till.currency) : null
  const close = useMutation({
    mutationFn: (minor: number) => api.closeTill(till.id, minor),
    // The till leaves the list once refreshed, so that waits for Done.
    onSuccess: (t) => setClosed(t),
    onError: (err) =>
      !setServerErrors(setError, ['counted'] as const, err, { counted_amount: 'counted' }) && notify.error(errorMessage(err)),
  })
  const done = () => {
    setOpen(false)
    if (closed) refresh()
    setClosed(null)
  }
  const variance = closed?.variance ?? 0
  const id = `counted-${till.id}`
  return (
    <>
      <Button
        variant="outline"
        className="border-bad text-bad-foreground hover:bg-bad"
        onClick={() => {
          reset()
          setClosed(null)
          setOpen(true)
        }}
      >
        <Lock aria-hidden="true" /> Close till
      </Button>
      {closed ? (
        <Dialog open={open} onOpenChange={(o) => !o && done()}>
          <DialogContent className="rounded-lg">
            <DialogHeader>
              <DialogTitle>{variance === 0 ? 'Till balanced' : variance < 0 ? 'Till short' : 'Till over'}</DialogTitle>
              <DialogDescription>Your {till.currency} till is closed.</DialogDescription>
            </DialogHeader>
            <DetailList
              columns={1}
              items={[
                { label: 'Expected', children: <Money amount={closed.expected_amount} currency={till.currency} /> },
                { label: 'Counted', children: <Money amount={closed.counted_amount} currency={till.currency} /> },
                { label: 'Variance', children: <Money amount={variance} currency={till.currency} signed /> },
              ]}
            />
            <DialogFooter>
              <Button onClick={done}>Done</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      ) : (
        <FormDialog
          open={open}
          onOpenChange={(o) => !o && done()}
          title={`Close your ${till.currency} till`}
          description="Count the cash in the drawer and enter the total. Any difference from what the ledger expects is posted as a shortage or an overage."
          okText="Close till"
          danger
          busy={close.isPending}
          onSubmit={handleSubmit((v) => close.mutate(parseMoney(v.counted, till.currency)!))}
        >
          <Field id={id} label="Cash counted" error={formState.errors.counted?.message}>
            <Controller
              control={control}
              name="counted"
              rules={{ validate: moneyCheck(till.currency, { allowZero: true }) }}
              render={({ field, fieldState }) => (
                <MoneyInput
                  id={id}
                  currency={till.currency}
                  autoFocus
                  value={field.value}
                  onChange={field.onChange}
                  onBlur={field.onBlur}
                  invalid={!!fieldState.error}
                  describedBy={fieldState.error ? `${id}-error` : undefined}
                />
              )}
            />
          </Field>
          <DetailList
            items={[
              { label: 'Expected now', children: <Money amount={till.balance} currency={till.currency} /> },
              ...(countedMinor !== null && till.balance !== undefined
                ? [{ label: 'Variance', children: <Money amount={countedMinor - till.balance} currency={till.currency} signed /> }]
                : []),
            ]}
          />
        </FormDialog>
      )}
    </>
  )
}

function OpenTillButton({ open: openCurrencies }: { open: string[] }) {
  const refresh = useRefreshTeller()
  const available = currencies.filter((c) => !openCurrencies.includes(c))
  const [currency, setCurrency] = useState<string | undefined>(undefined)
  const openTill = useMutation({
    mutationFn: (c: string) => api.openTill(c),
    onSuccess: (t) => {
      notify.success(`${t.currency} till opened`)
      setCurrency(undefined)
      refresh()
    },
    onError: (err) => {
      if (err instanceof ApiError && err.status === 409) refresh()
      notify.error(errorMessage(err))
    },
  })
  if (available.length === 0) return null
  const chosen = currency && available.includes(currency) ? currency : available[0]
  return (
    <div className="flex items-center gap-2">
      <Select value={chosen} onValueChange={setCurrency}>
        <SelectTrigger className="w-[96px] rounded-full bg-card" aria-label="Till currency">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {available.map((c) => (
            <SelectItem key={c} value={c}>{c}</SelectItem>
          ))}
        </SelectContent>
      </Select>
      <LoadingButton loading={openTill.isPending} onClick={() => openTill.mutate(chosen)}>
        <Plus aria-hidden="true" /> Open till
      </LoadingButton>
    </div>
  )
}

function TillCard({ till }: { till: Till }) {
  const movements = useQuery({ queryKey: ['till', till.id], queryFn: () => api.tillTransactions(till.id) })
  return (
    <Panel
      title={
        <span className="flex items-center gap-2">
          {till.currency} till <StatusTag value={till.status} />
        </span>
      }
      extra={<span className="text-[13px] text-muted-foreground">opened {formatDateTime(till.opened_at)}</span>}
    >
      <div className="glow rounded-md p-5">
        <div className="text-[13px] font-medium text-muted-foreground">In the drawer, by the ledger</div>
        <div className="mt-1 text-[34px] leading-tight font-light tracking-[-0.02em] tabular">
          {till.balance === undefined ? '—' : formatMoney(till.balance, till.currency)}
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        <TillMoveButton till={till} kind="float" />
        <TillMoveButton till={till} kind="return" />
        <CloseTillButton till={till} />
      </div>
      <DataTable<CashTransaction>
        rowKey="id"
        loading={movements.isLoading}
        rows={movements.data ?? []}
        pageSize={8}
        empty="No movements yet"
        columns={[
          { title: 'When', render: (t) => formatDateTime(t.created_at) },
          { title: 'Kind', render: (t) => label(t.kind) },
          { title: 'Amount', align: 'right', render: (t) => <Money amount={t.amount} currency={t.currency} /> },
          { title: 'Status', render: (t) => <StatusTag value={t.status} /> },
        ]}
      />
    </Panel>
  )
}

/** Counter finds an account by number and takes cash in or pays it out. */
function Counter({ tills }: { tills: Till[] }) {
  const queryClient = useQueryClient()
  const refresh = useRefreshTeller()
  const [number, setNumber] = useState('')
  const [direction, setDirection] = useState<'deposit' | 'withdrawal'>('deposit')
  const [last, setLast] = useState<CashResult | null>(null)
  const { control, register, handleSubmit, reset, setError, formState } = useForm<MoveValues>({
    defaultValues: { amount: '', note: '' },
  })
  const account = useQuery({
    queryKey: ['account-by-number', number],
    queryFn: () => api.accountByNumber(number),
    enabled: number !== '',
    retry: false,
  })
  const a: Account | undefined = account.data
  const till = a && tills.find((t) => t.currency === a.currency)

  const move = useMutation({
    mutationFn: (v: MoveValues) => {
      const amount = parseMoney(v.amount, a!.currency)!
      return direction === 'deposit' ? api.deposit(a!.id, amount, v.note) : api.withdraw(a!.id, amount, v.note)
    },
    onSuccess: (res) => {
      setLast(res)
      reset()
      refresh()
      void queryClient.invalidateQueries({ queryKey: ['account-by-number', number] })
      const what = `${label(res.transaction.kind)} of ${formatMoney(res.transaction.amount, res.transaction.currency)}`
      if (res.pending) notify.info(`${what} is waiting for the branch manager's approval`)
      else notify.success(`${what} posted`)
    },
    onError: (err) => !setServerErrors(setError, ['amount', 'note'] as const, err) && notify.error(errorMessage(err)),
  })

  const find = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    setNumber(String(new FormData(e.currentTarget).get('number') ?? '').replace(/\s/g, ''))
    setLast(null)
  }

  return (
    <Panel title="At the counter">
      <form role="search" onSubmit={find} className="flex w-full max-w-[460px] gap-2">
        <label className="sr-only" htmlFor="counter-account">Account number</label>
        <Input id="counter-account" name="number" type="search" inputMode="numeric" placeholder="Account number" className="rounded-full" />
        <Button type="submit">
          <Search aria-hidden="true" /> Find
        </Button>
      </form>
      {account.isFetching && !a && <p className="m-0 text-muted-foreground">Looking up…</p>}
      {account.error && (
        <ErrorAlert
          error={account.error instanceof ApiError && account.error.status === 404 ? new Error('No account with that number') : account.error}
        />
      )}
      {a && (
        <>
          <div className="rounded-md border p-4">
            <DetailList
              items={[
                { label: 'Account', children: <Link className="font-semibold" to={`/accounts/${a.id}`}>{a.account_number}</Link> },
                { label: 'Status', children: <StatusTag value={a.status} /> },
                { label: 'Product', children: a.product.name },
                { label: 'Customer', children: <Link to={`/customers/${a.customer_id}`}>Open customer</Link> },
                { label: 'Balance', children: <Money amount={a.balance} currency={a.currency} /> },
                { label: 'Daily withdrawal limit', children: formatMoney(a.product.daily_withdrawal_limit, a.currency) },
              ]}
            />
          </div>
          {!till ? (
            <Note tone="wait" title={`Open a ${a.currency} till to handle cash for this account.`} />
          ) : (
            <form noValidate onSubmit={handleSubmit((v) => move.mutate(v))} className="grid max-w-[460px] gap-4">
              <ToggleGroup
                type="single"
                aria-label="Deposit or withdrawal"
                value={direction}
                onValueChange={(v) => v && setDirection(v as 'deposit' | 'withdrawal')}
                className="w-fit gap-1 rounded-full bg-muted p-1"
              >
                <ToggleGroupItem value="deposit" className="rounded-full px-4 data-[state=on]:bg-card data-[state=on]:shadow-sm">
                  <ArrowDown aria-hidden="true" /> Deposit
                </ToggleGroupItem>
                <ToggleGroupItem value="withdrawal" className="rounded-full px-4 data-[state=on]:bg-card data-[state=on]:shadow-sm">
                  <ArrowUp aria-hidden="true" /> Withdrawal
                </ToggleGroupItem>
              </ToggleGroup>
              <Field
                id="counter-amount"
                label="Amount"
                error={formState.errors.amount?.message}
                hint={direction === 'withdrawal' ? 'Large withdrawals wait for the branch manager.' : undefined}
              >
                <Controller
                  control={control}
                  name="amount"
                  rules={{ validate: moneyCheck(a.currency) }}
                  render={({ field, fieldState }) => (
                    <MoneyInput
                      id="counter-amount"
                      currency={a.currency}
                      value={field.value}
                      onChange={field.onChange}
                      onBlur={field.onBlur}
                      invalid={!!fieldState.error}
                      describedBy={fieldState.error ? 'counter-amount-error' : undefined}
                    />
                  )}
                />
              </Field>
              <Field id="counter-note" label="Note" error={formState.errors.note?.message}>
                <Input maxLength={500} {...fieldProps('counter-note')} {...register('note')} />
              </Field>
              <div>
                <LoadingButton type="submit" loading={move.isPending} disabled={a.status !== 'active'}>
                  {direction === 'deposit' ? 'Take deposit' : 'Pay out'}
                </LoadingButton>
              </div>
            </form>
          )}
          {last && (
            <Note tone={last.pending ? 'wait' : 'good'} title={last.pending ? 'Waiting for approval' : 'Posted'}>
              {last.pending
                ? `This ${label(last.transaction.kind).toLowerCase()} of ${formatMoney(last.transaction.amount, last.transaction.currency)} is over the limit tellers may pay alone. Hand over the cash only once the branch manager approves it.`
                : `${label(last.transaction.kind)} of ${formatMoney(last.transaction.amount, last.transaction.currency)} is in the ledger.`}
            </Note>
          )}
        </>
      )}
    </Panel>
  )
}

export function TellerPage() {
  const tills = useQuery({ queryKey: ['tills'], queryFn: api.tills })
  const open = tills.data ?? []
  return (
    <>
      <PageHeader title="Teller" subtitle="Your tills, and cash at the counter" extra={<OpenTillButton open={open.map((t) => t.currency)} />} />
      <ErrorAlert error={tills.error} className="mb-4" />
      <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-2">
        <Counter tills={open} />
        <div className="grid min-w-0 gap-4">
          {!tills.isLoading && open.length === 0 && (
            <Panel>
              <p className="m-0 py-6 text-center text-muted-foreground">No open till. Open one to start the day.</p>
            </Panel>
          )}
          {open.map((t) => (
            <TillCard key={t.id} till={t} />
          ))}
          <ClosedTills />
        </div>
      </div>
    </>
  )
}
