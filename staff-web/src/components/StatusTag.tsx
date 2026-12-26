import type { ReactNode } from 'react'
import { label } from '../lib/format'
import { cn } from '../lib/utils'
import { Badge } from './ui/badge'

/** The four Sand tones a status can take, and neutral. */
export type Tone = 'good' | 'wait' | 'info' | 'bad' | 'neutral'

const tones: Record<Tone, string> = {
  good: 'bg-good text-good-foreground',
  wait: 'bg-wait text-wait-foreground',
  info: 'bg-info text-info-foreground',
  bad: 'bg-bad text-bad-foreground',
  neutral: 'bg-border text-muted-foreground',
}

const toneOf: Record<string, Tone> = {
  active: 'good',
  open: 'good',
  posted: 'good',
  approve: 'good',
  approved: 'good',
  succeeded: 'good',
  disbursed: 'good',
  paid: 'good',
  current: 'good',
  low: 'good',
  kyc_submitted: 'wait',
  pending_approval: 'wait',
  pending_review: 'wait',
  medium: 'wait',
  especially_mentioned: 'wait',
  substandard: 'wait',
  running: 'info',
  posting: 'info',
  pending_kyc: 'info',
  'request-info': 'info',
  submitted: 'info',
  recommended: 'info',
  disbursing: 'info',
  due: 'info',
  dormant: 'info',
  answered: 'info',
  unpaid: 'bad',
  rejected: 'bad',
  reject: 'bad',
  failed: 'bad',
  suspended: 'bad',
  frozen: 'bad',
  high: 'bad',
  declined: 'bad',
  written_off: 'bad',
  overdue: 'bad',
  doubtful: 'bad',
  loss: 'bad',
  skipped: 'neutral',
  closed: 'neutral',
  disabled: 'neutral',
  cancelled: 'neutral',
}

/** Pill is a small rounded label in one of the Sand tones. */
export function Pill({ tone = 'neutral', className, children }: { tone?: Tone; className?: string; children: ReactNode }) {
  return <Badge className={cn('rounded-full px-2.5 py-0.5 text-xs font-semibold', tones[tone], className)}>{children}</Badge>
}

/** StatusTag shows a status from the API as a pill in its tone. */
export function StatusTag({ value }: { value?: string | null }) {
  if (!value) return null
  return <Pill tone={toneOf[value] ?? 'neutral'}>{label(value)}</Pill>
}
