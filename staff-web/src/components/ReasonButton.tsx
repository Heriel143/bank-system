import { useState, type ReactNode } from 'react'
import { useForm } from 'react-hook-form'
import { errorMessage } from '../lib/errors'
import { notify } from '../lib/notify'
import { fieldProps } from '../lib/forms'
import { Field, FormDialog } from './forms'
import { Button } from './ui/button'
import { Textarea } from './ui/textarea'

/** ReasonButton asks for a reason in a dialog, then does something with it. */
export function ReasonButton({
  label,
  title,
  okText,
  danger,
  required = true,
  onConfirm,
  size,
  primary,
  buttonProps,
  description,
}: {
  label: ReactNode
  title: string
  okText?: string
  danger?: boolean
  required?: boolean
  onConfirm: (reason: string) => Promise<unknown>
  size?: 'sm' | 'default'
  primary?: boolean
  /** As Ant Design's: kept while screens move over. */
  buttonProps?: { size?: 'small'; type?: 'primary' }
  description?: ReactNode
}) {
  const [open, setOpen] = useState(false)
  const { register, handleSubmit, reset, formState } = useForm<{ reason: string }>({ defaultValues: { reason: '' } })
  const small = size === 'sm' || buttonProps?.size === 'small'
  const solid = primary || buttonProps?.type === 'primary'

  const submit = handleSubmit(async ({ reason }) => {
    try {
      await onConfirm(reason.trim())
      setOpen(false)
    } catch (err) {
      notify.error(errorMessage(err))
    }
  })

  return (
    <>
      <Button
        size={small ? 'sm' : 'default'}
        variant={danger ? 'outline' : solid ? 'default' : 'outline'}
        className={danger ? 'border-bad text-bad-foreground hover:bg-bad' : undefined}
        onClick={() => {
          reset()
          setOpen(true)
        }}
      >
        {label}
      </Button>
      <FormDialog
        open={open}
        onOpenChange={setOpen}
        title={title}
        description={description}
        okText={okText ?? title}
        danger={danger}
        busy={formState.isSubmitting}
        onSubmit={submit}
      >
        <Field id="reason" label="Reason" error={formState.errors.reason?.message}>
          <Textarea
            rows={3}
            maxLength={1000}
            autoFocus
            {...fieldProps('reason', formState.errors.reason?.message)}
            {...register('reason', { validate: (v) => !required || v.trim() !== '' || 'Give a reason' })}
          />
        </Field>
      </FormDialog>
    </>
  )
}
