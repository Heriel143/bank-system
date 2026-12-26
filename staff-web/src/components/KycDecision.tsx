import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Check, CircleHelp, X } from 'lucide-react'
import { useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { api, type KycAction, type RiskRating } from '../api'
import type { Customer } from '../api/types'
import { errorMessage, setServerErrors } from '../lib/errors'
import { fullName } from '../lib/format'
import { notify } from '../lib/notify'
import { fieldProps } from '../lib/forms'
import { Field, FormDialog } from './forms'
import { Button } from './ui/button'
import { Textarea } from './ui/textarea'
import { ToggleGroup, ToggleGroupItem } from './ui/toggle-group'

const titles: Record<KycAction, string> = {
  approve: 'Approve',
  reject: 'Reject',
  'request-info': 'Ask for more information',
}

interface Values {
  risk_rating?: RiskRating
  reason: string
}

/** KycDecision approves a customer with a risk rating, rejects them, or asks for more. */
export function KycDecision({ customer, onDone }: { customer: Customer; onDone?: (c: Customer) => void }) {
  const queryClient = useQueryClient()
  const [action, setAction] = useState<KycAction | null>(null)
  const { control, register, handleSubmit, reset, setError, formState } = useForm<Values>({ defaultValues: { reason: '' } })

  const decide = useMutation({
    mutationFn: (v: Values) =>
      api.decideKyc(customer.id, action!, {
        reason: v.reason.trim() || undefined,
        risk_rating: action === 'approve' ? v.risk_rating : undefined,
      }),
    onSuccess: (c) => {
      notify.success(`${fullName(c)}: ${titles[action!].toLowerCase()} recorded`)
      setAction(null)
      void queryClient.invalidateQueries({ queryKey: ['customers'] })
      void queryClient.invalidateQueries({ queryKey: ['customer', customer.id] })
      void queryClient.invalidateQueries({ queryKey: ['dashboard'] })
      onDone?.(c)
    },
    onError: (err) => {
      if (!setServerErrors(setError, ['risk_rating', 'reason'] as const, err)) notify.error(errorMessage(err))
    },
  })

  const open = (a: KycAction) => {
    reset({ reason: '', risk_rating: undefined })
    setAction(a)
  }
  const err = formState.errors

  return (
    <>
      <div className="flex flex-wrap gap-2">
        <Button onClick={() => open('approve')}>
          <Check aria-hidden="true" /> Approve
        </Button>
        <Button variant="outline" onClick={() => open('request-info')}>
          <CircleHelp aria-hidden="true" /> Request info
        </Button>
        <Button variant="outline" className="border-bad text-bad-foreground hover:bg-bad" onClick={() => open('reject')}>
          <X aria-hidden="true" /> Reject
        </Button>
      </div>
      <FormDialog
        open={action !== null}
        onOpenChange={(o) => !o && setAction(null)}
        title={action ? `${titles[action]}: ${fullName(customer)}` : ''}
        okText={action ? titles[action] : 'OK'}
        danger={action === 'reject'}
        busy={decide.isPending}
        onSubmit={handleSubmit((v) => decide.mutate(v))}
      >
        {action === 'approve' && (
          <Field id="risk_rating" label="Risk rating" error={err.risk_rating?.message}>
            <Controller
              control={control}
              name="risk_rating"
              rules={{ required: 'Choose a risk rating' }}
              render={({ field }) => (
                <ToggleGroup
                  type="single"
                  id="risk_rating"
                  aria-label="Risk rating"
                  value={field.value ?? ''}
                  onValueChange={(v) => v && field.onChange(v as RiskRating)}
                  className="gap-2"
                >
                  {(['low', 'medium', 'high'] as const).map((r) => (
                    <ToggleGroupItem key={r} value={r} className="rounded-full border px-4 capitalize data-[state=on]:bg-primary data-[state=on]:text-primary-foreground">
                      {r}
                    </ToggleGroupItem>
                  ))}
                </ToggleGroup>
              )}
            />
          </Field>
        )}
        <Field
          id="reason"
          label={action === 'approve' ? 'Note (optional)' : 'Reason: the customer reads this'}
          error={err.reason?.message}
        >
          <Textarea
            rows={3}
            maxLength={1000}
            {...fieldProps('reason', err.reason?.message)}
            {...register('reason', { validate: (v) => action === 'approve' || v.trim() !== '' || 'Give a reason' })}
          />
        </Field>
      </FormDialog>
    </>
  )
}
