import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router'
import { api } from '../api'
import type { ClassBook, Loan } from '../api/types'
import { useMe } from '../auth/context'
import { DataTable } from '../components/DataTable'
import { FilterSelect } from '../components/FilterSelect'
import { ErrorAlert, LoadingButton, Panel, Stat } from '../components/kit'
import { ClassTag } from '../components/LoanBits'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { Pill } from '../components/StatusTag'
import { Skeleton } from '../components/ui/skeleton'
import { TableCell, TableRow } from '../components/ui/table'
import { useBranches, useStaffNames } from '../lib/hooks'
import { classInfo, formatBps, loanClasses } from '../lib/loans'
import { formatMoney } from '../lib/money'

const CURRENCY = 'TZS'

/** LossLoans are the loans classed as loss: the ones a manager may propose writing off, and those proposed. */
function LossLoans({ branch }: { branch: string }) {
  const { staffName } = useStaffNames()
  const { branchName } = useBranches()
  const { data, isLoading, error } = useQuery({
    queryKey: ['loans', { status: 'active', classification: 'loss', branch }],
    queryFn: () => api.loans({ status: 'active', classification: 'loss', branch }),
  })
  return (
    <Panel title="Loss loans and write-offs" extra={<span className="text-[13px] text-muted-foreground">A manager proposes, an admin confirms</span>}>
      <ErrorAlert error={error} />
      <DataTable<Loan>
        rowKey="id"
        loading={isLoading}
        rows={data ?? []}
        empty="No loans are classed as loss."
        columns={[
          { title: 'Loan', render: (l) => <Link className="font-semibold" to={`/loans/${l.id}`}>{l.number}</Link> },
          { title: 'Customer', render: (l) => l.customer_name ?? '—' },
          { title: 'Branch', render: (l) => branchName(l.branch_id) },
          { title: 'Days behind', align: 'right', render: (l) => l.days_in_arrears },
          { title: 'Outstanding', align: 'right', render: (l) => <Money amount={l.outstanding} currency={l.product.currency} /> },
          {
            title: 'Write-off',
            render: (l) =>
              l.write_off_proposed_by ? (
                <Pill tone="bad">Proposed by {staffName(l.write_off_proposed_by)}: waiting for an admin</Pill>
              ) : (
                <Pill tone="neutral">Not proposed</Pill>
              ),
          },
        ]}
      />
    </Panel>
  )
}

/** The loan portfolio: outstanding and provision by class, PAR30, and (head office) the allowance in the books. */
export function LoanPortfolioPage() {
  const me = useMe()
  const branches = useBranches()
  const headOffice = me.branch_id === null
  const [branch, setBranch] = useState('')
  const { data: p, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['loan-portfolio', branch],
    queryFn: () => api.loanPortfolio(branch || undefined),
  })
  // Every class, in order, even those with no loans.
  const rows: ClassBook[] = loanClasses.map(
    (c) =>
      p?.classes.find((b) => b.classification === c.value) ?? {
        classification: c.value,
        loans: 0,
        outstanding: 0,
        provision_bps: 0,
        provision: 0,
      },
  )
  const linkTo = (classification: string) =>
    `/loans?status=active&classification=${classification}${branch ? `&branch=${branch}` : ''}`

  const bar: Record<string, string> = { green: 'bg-money-in', gold: 'bg-peach', orange: 'bg-ember', volcano: 'bg-destructive/80', red: 'bg-destructive' }

  return (
    <>
      <PageHeader
        title="Loan portfolio"
        subtitle={headOffice ? (branch ? branches.branchName(branch) : 'The whole bank') : branches.branchName(me.branch_id)}
        extra={
          <>
            {headOffice && (
              <FilterSelect
                label="Branch"
                className="w-[200px] bg-card"
                value={branch}
                onChange={setBranch}
                options={[{ value: '', label: 'Every branch' }, ...(branches.data ?? []).map((b) => ({ value: b.id, label: b.name }))]}
              />
            )}
            <LoadingButton variant="outline" onClick={() => void refetch()} loading={isFetching}>
              Refresh
            </LoadingButton>
          </>
        }
      />
      <ErrorAlert error={error} className="mb-4" />
      {isLoading && <Skeleton className="h-64 w-full rounded-lg" />}
      {p && (
        <div className="grid gap-4">
          <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
            <Panel className="glow">
              <Stat title="Active loans" value={p.loans} />
            </Panel>
            <Panel>
              <Stat title="Outstanding" value={formatMoney(p.outstanding, CURRENCY)} />
            </Panel>
            <Panel>
              <Stat
                title="Provision required"
                value={formatMoney(p.provision, CURRENCY)}
                note={
                  p.allowance !== undefined &&
                  `Allowance in the books: ${formatMoney(p.allowance, CURRENCY)}${p.provisioned_for ? ` (month-end ${p.provisioned_for})` : ''}`
                }
              />
            </Panel>
            <Panel>
              <Stat
                title="PAR30"
                value={<span className={p.par30_bps > 500 ? 'text-destructive' : undefined}>{formatBps(p.par30_bps)}</span>}
                note={`${formatMoney(p.par30, CURRENCY)} more than 30 days behind`}
              />
            </Panel>
          </div>
          <Panel title="By classification">
            <DataTable<ClassBook>
              rowKey="classification"
              rows={rows}
              columns={[
                { title: 'Class', render: (c) => <ClassTag value={c.classification} /> },
                { title: 'Days behind', render: (c) => classInfo(c.classification).days },
                {
                  title: 'Loans',
                  align: 'right',
                  render: (c) => (c.loans > 0 ? <Link className="font-semibold" to={linkTo(c.classification)}>{c.loans}</Link> : 0),
                },
                { title: 'Outstanding', align: 'right', render: (c) => <Money amount={c.outstanding} currency={CURRENCY} /> },
                {
                  title: 'Share of the book',
                  width: 220,
                  render: (c) => {
                    const pct = p.outstanding > 0 ? Math.round((c.outstanding * 1000) / p.outstanding) / 10 : 0
                    return (
                      <div className="flex items-center gap-2">
                        <div
                          className="h-2 flex-1 overflow-hidden rounded-full bg-muted"
                          role="progressbar"
                          aria-valuenow={pct}
                          aria-valuemin={0}
                          aria-valuemax={100}
                          aria-label={`${classInfo(c.classification).label}: share of the book`}
                        >
                          <div className={`h-full rounded-full ${bar[classInfo(c.classification).color] ?? 'bg-primary'}`} style={{ width: `${pct}%` }} />
                        </div>
                        <span className="w-12 text-right text-xs tabular">{pct}%</span>
                      </div>
                    )
                  },
                },
                { title: 'Provision rate', align: 'right', render: (c) => (c.loans > 0 ? formatBps(c.provision_bps) : '—') },
                { title: 'Provision', align: 'right', render: (c) => <Money amount={c.provision} currency={CURRENCY} /> },
              ]}
              footer={
                <TableRow className="hover:bg-transparent">
                  <TableCell colSpan={2}>Total</TableCell>
                  <TableCell className="text-right">{p.loans}</TableCell>
                  <TableCell className="text-right">
                    <Money amount={p.outstanding} currency={CURRENCY} />
                  </TableCell>
                  <TableCell />
                  <TableCell />
                  <TableCell className="text-right">
                    <Money amount={p.provision} currency={CURRENCY} />
                  </TableCell>
                </TableRow>
              }
            />
          </Panel>
          <LossLoans branch={headOffice ? branch : ''} />
        </div>
      )}
    </>
  )
}
