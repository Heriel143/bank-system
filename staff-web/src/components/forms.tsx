import { LoaderCircle } from 'lucide-react'
import type { FormEvent, ReactNode } from 'react'
import { cn } from '../lib/utils'
import { Button } from './ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from './ui/dialog'
import { Label } from './ui/label'

/** Field is a form field: its label, the control, a hint, and what's wrong with it. */
export function Field({
  id,
  label,
  error,
  hint,
  children,
  className,
}: {
  id: string
  label: ReactNode
  error?: string
  hint?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <div className={cn('grid gap-1.5', className)}>
      <Label htmlFor={id} className="text-[13px] font-semibold">
        {label}
      </Label>
      {children}
      {hint && !error && <p className="m-0 text-xs text-muted-foreground">{hint}</p>}
      {error && (
        <p id={`${id}-error`} role="alert" className="m-0 text-xs font-medium text-destructive">
          {error}
        </p>
      )}
    </div>
  )
}

/**
 * FormDialog is a dialog that holds a form: a title, the fields, Cancel and
 * the button that sends it.
 */
export function FormDialog({
  open,
  onOpenChange,
  title,
  description,
  okText,
  danger,
  busy,
  onSubmit,
  children,
  wide,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: ReactNode
  description?: ReactNode
  okText: string
  danger?: boolean
  busy?: boolean
  onSubmit: (e: FormEvent<HTMLFormElement>) => void
  children: ReactNode
  wide?: boolean
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className={cn('max-h-[92vh] overflow-y-auto rounded-lg', wide && 'sm:max-w-4xl')}>
        <form onSubmit={onSubmit} noValidate className="grid gap-5">
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            {description ? (
              <DialogDescription asChild>
                <div>{description}</div>
              </DialogDescription>
            ) : (
              <DialogDescription className="sr-only">{typeof title === 'string' ? title : okText}</DialogDescription>
            )}
          </DialogHeader>
          <div className="grid gap-4">{children}</div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" disabled={busy} className={cn(danger && 'bg-destructive text-white hover:bg-destructive/90')}>
              {busy && <LoaderCircle className="animate-spin motion-reduce:animate-none" aria-hidden="true" />}
              {okText}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

/** ChoiceList is one choice among a few, each a card with a title and a line. */
export function ChoiceList<V extends string>({
  name,
  value,
  onChange,
  options,
  label,
}: {
  name: string
  value: V | undefined
  onChange: (v: V) => void
  options: { value: V; title: ReactNode; detail?: ReactNode }[]
  label: string
}) {
  return (
    <fieldset className="m-0 grid gap-2 border-0 p-0">
      <legend className="sr-only">{label}</legend>
      {options.map((o) => (
        <label
          key={o.value}
          className={cn(
            'flex cursor-pointer items-start gap-3 rounded-md border bg-card p-3.5 transition-colors hover:bg-muted',
            value === o.value && 'border-primary bg-muted',
          )}
        >
          <input
            type="radio"
            name={name}
            value={o.value}
            checked={value === o.value}
            onChange={() => onChange(o.value)}
            className="mt-1 size-4 accent-[#181512]"
          />
          <span>
            <span className="block font-semibold">{o.title}</span>
            {o.detail && <span className="block text-[13px] text-muted-foreground">{o.detail}</span>}
          </span>
        </label>
      ))}
    </fieldset>
  )
}
