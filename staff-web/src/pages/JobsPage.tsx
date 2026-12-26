import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, App, Button, Card, Col, Input, Popconfirm, Row, Space, Table, Tag, Typography } from 'antd'
import { useState } from 'react'
import { api } from '../api'
import type { JobName, JobRun } from '../api/types'
import { PageHeader } from '../components/PageHeader'
import { StatusTag } from '../components/StatusTag'
import { ApiError } from '../api/client'
import { asOfRFC3339, firstOfNextMonth } from '../lib/asOf'
import { errorMessage } from '../lib/errors'
import { formatDateTime, humanize, label } from '../lib/format'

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
  if (value === null || value === undefined) return <Typography.Text type="secondary">—</Typography.Text>
  if (typeof value !== 'object') return <>{String(value)}</>
  const entries = Object.entries(value as Record<string, unknown>)
  if (entries.length === 0) return <Typography.Text type="secondary">Nothing to do</Typography.Text>
  return (
    <Space size={[4, 4]} wrap>
      {entries.map(([k, v]) => (
        <Tag key={k}>
          {humanize(k)}: <b>{typeof v === 'object' ? JSON.stringify(v) : String(v)}</b>
        </Tag>
      ))}
    </Space>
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
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [asOf, setAsOf] = useState('')
  const [lastRuns, setLastRuns] = useState<ManualRun[]>([])
  const runs = useQuery({ queryKey: ['job-runs'], queryFn: api.jobRuns, refetchInterval: 30_000 })
  const asOfValue = asOfRFC3339(asOf)

  const run = useMutation({
    mutationFn: ({ job, asOf }: { job: JobName; asOf?: string }) => api.runJob(job, asOf),
    onSuccess: (res, { job, asOf }) => {
      message.success(`${label(job)} done`)
      setLastRuns((l) => [{ job, asOf, at: new Date().toISOString(), result: res.result }, ...l].slice(0, 10))
      // Money moved: balances, charges and statements may all have changed.
      void queryClient.invalidateQueries()
    },
    onError: (err, { job, asOf }) => {
      const text =
        err instanceof ApiError && err.code === 'no_time_travel'
          ? 'This server runs jobs only as of now: running as of another moment works only in development.'
          : errorMessage(err)
      message.error(text)
      setLastRuns((l) => [{ job, asOf, at: new Date().toISOString(), error: text }, ...l].slice(0, 10))
    },
  })

  return (
    <>
      <PageHeader
        title="Jobs"
        subtitle="The bank's scheduled work. Each job is safe to run again: what's already done is counted, not repeated."
        extra={<Button onClick={() => void runs.refetch()} loading={runs.isFetching}>Refresh</Button>}
      />

      <Card title="Run now" style={{ marginBottom: 16 }}>
        <Space wrap align="center" style={{ marginBottom: 16 }}>
          <Typography.Text>As of (EAT, development only):</Typography.Text>
          <Input
            type="datetime-local"
            aria-label="As of"
            value={asOf}
            onChange={(e) => setAsOf(e.target.value)}
            style={{ width: 220 }}
            status={asOf && !asOfValue ? 'error' : undefined}
          />
          <Button onClick={() => setAsOf(firstOfNextMonth())}>1st of next month</Button>
          {asOf && <Button type="link" onClick={() => setAsOf('')}>Clear: run as of now</Button>}
        </Space>
        <Row gutter={[16, 16]}>
          {jobs.map((j) => (
            <Col key={j.name} xs={24} md={12} xl={6}>
              <Card size="small" type="inner" title={label(j.name)} extra={<Typography.Text type="secondary">{j.schedule}</Typography.Text>}>
                <Typography.Paragraph style={{ minHeight: 44 }}>{j.description}</Typography.Paragraph>
                <Popconfirm
                  title={`Run ${label(j.name).toLowerCase()} ${asOfValue ? `as of ${asOf.replace('T', ' ')} EAT` : 'now'}?`}
                  okText="Run"
                  onConfirm={() => run.mutateAsync({ job: j.name, asOf: asOfValue }).catch(() => undefined)}
                >
                  <Button type="primary" loading={run.isPending && run.variables?.job === j.name} disabled={!!asOf && !asOfValue}>
                    Run {asOfValue ? 'as of then' : 'now'}
                  </Button>
                </Popconfirm>
              </Card>
            </Col>
          ))}
        </Row>
        {lastRuns.length > 0 && (
          <Table<ManualRun>
            style={{ marginTop: 16 }}
            size="small"
            rowKey={(r) => r.at + r.job}
            dataSource={lastRuns}
            pagination={false}
            title={() => <Typography.Text strong>Run from this page</Typography.Text>}
            columns={[
              { title: 'When', render: (_, r) => formatDateTime(r.at) },
              { title: 'Job', render: (_, r) => label(r.job) },
              { title: 'As of', render: (_, r) => (r.asOf ? formatDateTime(r.asOf) : 'Now') },
              {
                title: 'Result',
                render: (_, r) => (r.error ? <Typography.Text type="danger">{r.error}</Typography.Text> : <Summary value={r.result} />),
              },
            ]}
          />
        )}
      </Card>

      <Card title="Recent scheduled runs">
        {runs.error && <Alert type="error" showIcon title={errorMessage(runs.error)} style={{ marginBottom: 16 }} />}
        <Table<JobRun>
          rowKey="id"
          size="small"
          loading={runs.isLoading}
          dataSource={runs.data ?? []}
          pagination={{ pageSize: 20, hideOnSinglePage: true }}
          locale={{ emptyText: 'No scheduled runs yet.' }}
          columns={[
            { title: 'Job', render: (_, r) => label(r.job) },
            { title: 'For', render: (_, r) => formatDateTime(r.slot) },
            { title: 'Status', render: (_, r) => <StatusTag value={r.status} /> },
            { title: 'Started', render: (_, r) => formatDateTime(r.started_at) },
            { title: 'Took', render: (_, r) => duration(r) },
            { title: 'Summary', render: (_, r) => <Summary value={r.summary} /> },
          ]}
        />
      </Card>
    </>
  )
}
