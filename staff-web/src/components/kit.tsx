import { Check, CircleAlert, Copy, Info, LoaderCircle } from 'lucide-react'
import { useState, type ComponentProps, type ReactNode } from 'react'
import { errorMessage } from '../lib/errors'
import { cn } from '../lib/utils'
import { Alert, AlertDescription, AlertTitle } from './ui/alert'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from './ui/alert-dialog'
import { Button } from './ui/button'
import { Card } from './ui/card'

// The small pieces every screen uses, in the Sand look.

/** Panel is a white card with an optional title and actions on its right. */
export function Panel({
  title,
  extra,
  children,
  className,
}: {
  title?: ReactNode
  extra?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <Card className={cn('min-w-0 gap-4 rounded-lg border-0 p-6 shadow-none', className)}>
      {(title || extra) && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          {title && <h2 className="m-0 text-lg font-semibold">{title}</h2>}
          {extra && <div className="flex flex-wrap items-center gap-2">{extra}</div>}
        </div>
      )}
      {children}
    </Card>
  )
}

/** DetailList shows labelled values in a grid: a person's details, a loan's terms. */
export function DetailList({
  items,
  columns = 2,
  className,
}: {
  items: { label: ReactNode; children: ReactNode; wide?: boolean }[]
  columns?: 1 | 2 | 3
  className?: string
}) {
  const cols = { 1: 'sm:grid-cols-1', 2: 'sm:grid-cols-2', 3: 'sm:grid-cols-2 lg:grid-cols-3' }[columns]
  return (
    <dl className={cn('m-0 grid grid-cols-1 gap-x-8 gap-y-4', cols, className)}>
      {items.map((it, i) => (
        <div key={i} className={cn('min-w-0', it.wide && 'sm:col-span-full')}>
          <dt className="text-[13px] font-medium text-muted-foreground">{it.label}</dt>
          <dd className="m-0 mt-0.5 break-words">{it.children ?? '—'}</dd>
        </div>
      ))}
    </dl>
  )
}

/** ErrorAlert shows what went wrong, in words staff can act on. */
export function ErrorAlert({ error, className }: { error: unknown; className?: string }) {
  if (!error) return null
  return (
    <Alert variant="destructive" className={cn('border-bad bg-bad text-bad-foreground', className)}>
      <CircleAlert />
      <AlertTitle>{errorMessage(error)}</AlertTitle>
    </Alert>
  )
}

/** Note is a quiet, tinted message: info, a warning, or good news. */
export function Note({
  tone = 'info',
  title,
  children,
  className,
}: {
  tone?: 'info' | 'wait' | 'good' | 'bad'
  title?: ReactNode
  children?: ReactNode
  className?: string
}) {
  const tones = {
    info: 'bg-info text-info-foreground',
    wait: 'bg-wait text-wait-foreground',
    good: 'bg-good text-good-foreground',
    bad: 'bg-bad text-bad-foreground',
  }
  return (
    <Alert className={cn('border-0', tones[tone], className)}>
      {tone === 'bad' ? <CircleAlert /> : <Info />}
      {title && <AlertTitle>{title}</AlertTitle>}
      {children && <AlertDescription className="text-current/90">{children}</AlertDescription>}
    </Alert>
  )
}

/** Spinner is a small turning circle, for a wait that has no shape yet. */
export function Spinner({ className, label = 'Loading' }: { className?: string; label?: string }) {
  return (
    <span role="status" className={cn('inline-flex items-center gap-2 text-muted-foreground', className)}>
      <LoaderCircle className="size-5 animate-spin motion-reduce:animate-none" aria-hidden="true" />
      <span className="sr-only">{label}</span>
    </span>
  )
}

/** Stat is a labelled figure. */
export function Stat({ title, value, note, className }: { title: ReactNode; value: ReactNode; note?: ReactNode; className?: string }) {
  return (
    <div className={className}>
      <div className="text-[13px] font-medium text-muted-foreground">{title}</div>
      <div className="mt-1 text-[28px] leading-tight font-light tracking-[-0.02em] tabular">{value}</div>
      {note && <div className="text-xs text-muted-foreground">{note}</div>}
    </div>
  )
}

/**
 * ConfirmButton asks before it acts: a button, then a dialog with the
 * question and the same words on the button that does it.
 */
export function ConfirmButton({
  title,
  description,
  confirmLabel,
  onConfirm,
  children,
  variant = 'default',
  size,
  disabled,
  loading,
  destructive,
}: {
  title: ReactNode
  description?: ReactNode
  confirmLabel: string
  onConfirm: () => unknown
  children: ReactNode
  variant?: 'default' | 'outline' | 'secondary' | 'ghost' | 'destructive'
  size?: 'default' | 'sm' | 'lg'
  disabled?: boolean
  loading?: boolean
  destructive?: boolean
}) {
  const [open, setOpen] = useState(false)
  return (
    <AlertDialog open={open} onOpenChange={setOpen}>
      <AlertDialogTrigger asChild>
        <Button variant={variant} size={size} disabled={disabled || loading}>
          {loading && <LoaderCircle className="animate-spin" aria-hidden="true" />}
          {children}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent className="rounded-lg">
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          {description && <AlertDialogDescription>{description}</AlertDialogDescription>}
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            className={cn(destructive && 'bg-destructive text-white hover:bg-destructive/90')}
            onClick={() => {
              setOpen(false)
              void onConfirm()
            }}
          >
            {confirmLabel}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}

/** LoadingButton is a Button that turns while its work is under way. */
export function LoadingButton({
  loading,
  children,
  disabled,
  ...props
}: ComponentProps<typeof Button> & { loading?: boolean }) {
  return (
    <Button disabled={disabled || loading} {...props}>
      {loading && <LoaderCircle className="animate-spin motion-reduce:animate-none" aria-hidden="true" />}
      {children}
    </Button>
  )
}

/** CopyText is text with a button that copies it. */
export function CopyText({ text, className }: { text: string; className?: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <span className={cn('inline-flex items-center gap-1.5', className)}>
      <span className="tabular">{text}</span>
      <Button
        type="button"
        variant="ghost"
        size="icon-xs"
        aria-label={copied ? 'Copied' : `Copy ${text}`}
        onClick={() => {
          void navigator.clipboard?.writeText(text)
          setCopied(true)
          setTimeout(() => setCopied(false), 1500)
        }}
      >
        {copied ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
      </Button>
    </span>
  )
}
