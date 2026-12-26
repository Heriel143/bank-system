import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useState } from 'react'
import { Controller, useForm, useWatch } from 'react-hook-form'
import { api } from '../api'
import type { Vault } from '../api/types'
import { useMe } from '../auth/context'
import { ClosedTills } from '../components/ClosedTills'
import { Field, FormDialog } from '../components/forms'
import { ErrorAlert, Panel, Stat } from '../components/kit'
import { MoneyInput } from '../components/MoneyInput'
import { PageHeader } from '../components/PageHeader'
import { Button } from '../components/ui/button'
import { Input } from '../components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../components/ui/select'
import { Skeleton } from '../components/ui/skeleton'
import { errorMessage, setServerErrors } from '../lib/errors'
import { fieldProps } from '../lib/forms'
import { useBranches } from '../lib/hooks'
import { formatMoney, parseMoney } from '../lib/money'
import { moneyCheck } from '../lib/moneyRules'
import { notify } from '../lib/notify'

interface CashInValues {
  branch_id: string
  currency: string
  amount: string
  note: string
}

/** CashInButton records cash arriving at a vault: from the central bank, say. */
function CashInButton() {
  const me = useMe()
  const queryClient = useQueryClient()
  const branches = useBranches()
  const [open, setOpen] = useState(false)
  const defaults = { branch_id: me.branch_id ?? '', currency: 'TZS', amount: '', note: '' }
  const { control, register, handleSubmit, reset, setError, formState } = useForm<CashInValues>({ defaultValues: defaults })
  const currency = useWatch({ control, name: 'currency' }) || 'TZS'
  const errors = formState.errors
  const cashIn = useMutation({
    mutationFn: (v: CashInValues) => api.vaultCashIn(v.branch_id, v.currency, parseMoney(v.amount, v.currency)!, v.note),
    onSuccess: (t) => {
      setOpen(false)
      notify.success(`${formatMoney(t.amount, t.currency)} into the vault`)
      void queryClient.invalidateQueries({ queryKey: ['vaults'] })
    },
    onError: (err) =>
      !setServerErrors(setError, ['branch_id', 'currency', 'amount', 'note'] as const, err) && notify.error(errorMessage(err)),
  })
  return (
    <>
      <Button
        onClick={() => {
          reset(defaults)
          setOpen(true)
        }}
      >
        <Plus aria-hidden="true" /> Cash in
      </Button>
      <FormDialog
        open={open}
        onOpenChange={setOpen}
        title="Cash into a vault"
        okText="Record cash-in"
        busy={cashIn.isPending}
        onSubmit={handleSubmit((v) => cashIn.mutate(v))}
      >
        <Field id="cashin-branch" label="Branch" error={errors.branch_id?.message}>
          <Controller
            control={control}
            name="branch_id"
            rules={{ required: 'Choose a branch' }}
            render={({ field }) => (
              <Select value={field.value} onValueChange={field.onChange} disabled={!!me.branch_id}>
                <SelectTrigger id="cashin-branch" className="w-full" aria-invalid={errors.branch_id ? true : undefined}>
                  <SelectValue placeholder="Choose a branch" />
                </SelectTrigger>
                <SelectContent>
                  {(branches.data ?? []).map((b) => (
                    <SelectItem key={b.id} value={b.id}>{`${b.name} (${b.code})`}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </Field>
        <Field id="cashin-currency" label="Currency">
          <Controller
            control={control}
            name="currency"
            render={({ field }) => (
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger id="cashin-currency" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="TZS">TZS</SelectItem>
                  <SelectItem value="USD">USD</SelectItem>
                </SelectContent>
              </Select>
            )}
          />
        </Field>
        <Field id="cashin-amount" label="Amount" error={errors.amount?.message}>
          <Controller
            control={control}
            name="amount"
            rules={{ validate: (v) => moneyCheck(currency)(v) }}
            render={({ field, fieldState }) => (
              <MoneyInput
                id="cashin-amount"
                currency={currency}
                value={field.value}
                onChange={field.onChange}
                onBlur={field.onBlur}
                invalid={!!fieldState.error}
                describedBy={fieldState.error ? 'cashin-amount-error' : undefined}
              />
            )}
          />
        </Field>
        <Field id="cashin-note" label="Note" error={errors.note?.message}>
          <Input maxLength={500} placeholder="Delivery from the central bank" {...fieldProps('cashin-note')} {...register('note')} />
        </Field>
      </FormDialog>
    </>
  )
}

export function VaultsPage() {
  const { branchName } = useBranches()
  const { data, isLoading, error } = useQuery({ queryKey: ['vaults'], queryFn: api.vaults })
  const byBranch = new Map<string, Vault[]>()
  for (const v of data ?? []) byBranch.set(v.branch_id, [...(byBranch.get(v.branch_id) ?? []), v])

  return (
    <>
      <PageHeader title="Vaults" subtitle="Cash held at each branch, by the ledger" extra={<CashInButton />} />
      <ErrorAlert error={error} className="mb-4" />
      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        {isLoading && <Skeleton className="h-32 rounded-lg md:col-span-2" />}
        {!isLoading && byBranch.size === 0 && (
          <Panel className="md:col-span-2">
            <p className="m-0 text-muted-foreground">No vaults yet: the first cash-in opens one.</p>
          </Panel>
        )}
        {[...byBranch.entries()].map(([branchId, vaults]) => (
          <Panel key={branchId} title={branchName(branchId)}>
            <div className="grid grid-cols-2 gap-4">
              {vaults.map((v) => (
                <Stat key={v.currency} title={v.currency} value={formatMoney(v.balance, v.currency)} />
              ))}
            </div>
          </Panel>
        ))}
      </div>
      <div className="mt-4">
        <ClosedTills showTeller />
      </div>
    </>
  )
}
