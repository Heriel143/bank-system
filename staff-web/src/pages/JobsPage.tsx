import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../api'
import type { JobName, JobRun } from '../api/types'
import { DataTable } from '../components/DataTable'
import { ConfirmButton, ErrorAlert, LoadingButton, Panel } from '../components/kit'
import { PageHeader } from '../components/PageHeader'
import { Pill, StatusTag } from '../components/StatusTag'
import { Button } from '../components/ui/button'
import { Input } from '../components/ui/input'
import { ApiError } from '../api/client'
import { asOfRFC3339, firstOfNextMonth } from '../lib/asOf'
import { errorMessage } from '../lib/errors'
import { formatDateTime, humanize, label } from '../lib/format'
import { notify } from '../lib/notify'

const jobs: { name: JobName; schedule: string; description: string }[] = [
  {
    name: 'accrue-interest',
    schedule: 'Nightly',
    description: 'Adds a day of interest on savings balances, up to yesterday. Paid out at month-end.',
  },
  {
    name: 'month-end',
    schedule: 'Monthly',
    description: "On the 1st: pays last month's interest, less 10% withholding tax, and charges the monthly fees.",
  },
  {
    name: 'dormancy',
    schedule: 'Nightly',
    description: 'Marks accounts dormant when the customer has moved no money out for a year.',
  },
  {
    name: 'loan-collections',
    schedule: 'Daily',
    description: 'Charges interest due, collects instalments, adds late penalties after the grace days, and reclassifies loans by days in arrears.',
  },
]

/** Summary shows a job's counts, like "Accounts 12 · Already done 0". */
function Summary({ value }: { value: unknown }) {
  if (value === null || value === undefined) return <span className="text-muted-foreground">—</span>
  if (typeof value !== 'object') return <>{String(value)}</>
  const entries = Object.entries(value as Record<string, unknown>)
  if (entries.length === 0) return <span className="text-muted-foreground">Nothing to do</span>
  return (
    <span className="flex flex-wrap gap-1">
      {entries.map(([k, v]) => (
        <Pill key={k} tone="neutral">
          {humanize(k)}: <b className="ml-1">{typeof v === 'object' ? JSON.stringify(v) : String(v)}</b>
        </Pill>
      ))}
    </span>
  )
}

function duration(run: JobRun): string {
  if (!run.finished_at) return '—'
  const ms = new Date(run.finished_at).getTime() - new Date(run.started_at).getTime()
  return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`
}

interface ManualRun {
  job: JobName
  asOf?: string
  at: string
  result?: unknown
  error?: string
}

/** The scheduled jobs: what ran, and running one now. */
export function JobsPage() {
  const queryClient = useQueryClient()
  const [asOf, setAsOf] = useState('')
  const [lastRuns, setLastRuns] = useState<ManualRun[]>([])
  const runs = useQuery({ queryKey: ['job-runs'], queryFn: api.jobRuns, refetchInterval: 30_000 })
  const asOfValue = asOfRFC3339(asOf)

  const run = useMutation({
    mutationFn: ({ job, asOf }: { job: JobName; asOf?: string }) => api.runJob(job, asOf),
    onSuccess: (res, { job, asOf }) => {
      notify.success(`${label(job)} done`)
      setLastRuns((l) => [{ job, asOf, at: new Date().toISOString(), result: res.result }, ...l].slice(0, 10))
      // Money moved: balances, charges and statements may all have changed.
      void queryClient.invalidateQueries()
    },
    onError: (err, { job, asOf }) => {
      const text =
        err instanceof ApiError && err.code === 'no_time_travel'
          ? 'This server runs jobs only as of now: running as of another moment works only in development.'
          : errorMessage(err)
      notify.error(text)
      setLastRuns((l) => [{ job, asOf, at: new Date().toISOString(), error: text }, ...l].slice(0, 10))
    },
  })

  return (
    <>
      <PageHeader
        title="Jobs"
        subtitle="The bank's scheduled work. Each job is safe to run again: what's already done is counted, not repeated."
        extra={
          <LoadingButton variant="outline" onClick={() => void runs.refetch()} loading={runs.isFetching}>
            Refresh
          </LoadingButton>
        }
      />

      <div className="grid gap-4">
        <Panel title="Run now">
          <div className="flex flex-wrap items-center gap-2">
            <label htmlFor="jobs-as-of">As of (EAT, development only):</label>
            <Input
              id="jobs-as-of"
              type="datetime-local"
              value={asOf}
              onChange={(e) => setAsOf(e.target.value)}
              className="w-[230px]"
              aria-invalid={asOf && !asOfValue ? true : undefined}
            />
            <Button variant="outline" onClick={() => setAsOf(firstOfNextMonth())}>
              1st of next month
            </Button>
            {asOf && (
              <Button variant="link" onClick={() => setAsOf('')}>
                Clear: run as of now
              </Button>
            )}
          </div>
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-4">
            {jobs.map((j) => (
              <div key={j.name} className="flex flex-col gap-3 rounded-md border p-4">
                <div className="flex items-center justify-between gap-2">
                  <h3 className="m-0 text-base font-semibold">{label(j.name)}</h3>
                  <span className="text-xs text-muted-foreground">{j.schedule}</span>
                </div>
                <p className="m-0 flex-1 text-[13px] text-muted-foreground">{j.description}</p>
                <div>
                  <ConfirmButton
                    title={`Run ${label(j.name).toLowerCase()} ${asOfValue ? `as of ${asOf.replace('T', ' ')} EAT` : 'now'}?`}
                    confirmLabel="Run"
                    loading={run.isPending && run.variables?.job === j.name}
                    disabled={!!asOf && !asOfValue}
                    onConfirm={() => run.mutateAsync({ job: j.name, asOf: asOfValue }).catch(() => undefined)}
                  >
                    Run {asOfValue ? 'as of then' : 'now'}
                  </ConfirmButton>
                </div>
              </div>
            ))}
          </div>
          {lastRuns.length > 0 && (
            <>
              <h3 className="m-0 mt-2 text-base font-semibold">Run from this page</h3>
              <DataTable<ManualRun>
                rowKey={(r) => r.at + r.job}
                rows={lastRuns}
                columns={[
                  { title: 'When', render: (r) => formatDateTime(r.at) },
                  { title: 'Job', render: (r) => label(r.job) },
                  { title: 'As of', render: (r) => (r.asOf ? formatDateTime(r.asOf) : 'Now') },
                  {
                    title: 'Result',
                    wrap: true,
                    render: (r) => (r.error ? <span className="text-destructive">{r.error}</span> : <Summary value={r.result} />),
                  },
                ]}
              />
            </>
          )}
        </Panel>

        <Panel title="Recent scheduled runs">
          <ErrorAlert error={runs.error} />
          <DataTable<JobRun>
            rowKey="id"
            loading={runs.isLoading}
            rows={runs.data ?? []}
            pageSize={20}
            empty="No scheduled runs yet."
            columns={[
              { title: 'Job', render: (r) => label(r.job) },
              { title: 'For', render: (r) => formatDateTime(r.slot) },
              { title: 'Status', render: (r) => <StatusTag value={r.status} /> },
              { title: 'Started', render: (r) => formatDateTime(r.started_at) },
              { title: 'Took', render: (r) => duration(r) },
              { title: 'Summary', wrap: true, render: (r) => <Summary value={r.summary} /> },
            ]}
          />
        </Panel>
      </div>
    </>
  )
}
