import { useQuery } from '@tanstack/react-query'
import { Alert, Button, Card, Col, Progress, Row, Select, Skeleton, Statistic, Table, Tag, Typography } from 'antd'
import { useState } from 'react'
import { Link } from 'react-router'
import { api } from '../api'
import type { ClassBook, Loan } from '../api/types'
import { useMe } from '../auth/context'
import { ClassTag } from '../components/LoanBits'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { errorMessage } from '../lib/errors'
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
    <Card title="Loss loans and write-offs" extra={<Typography.Text type="secondary">A manager proposes, an admin confirms</Typography.Text>}>
      {error && <Alert type="error" showIcon title={errorMessage(error)} />}
      <Table<Loan>
        rowKey="id"
        size="small"
        loading={isLoading}
        dataSource={data ?? []}
        pagination={false}
        locale={{ emptyText: 'No loans are classed as loss.' }}
        columns={[
          { title: 'Loan', render: (_, l) => <Link to={`/loans/${l.id}`}>{l.number}</Link> },
          { title: 'Customer', render: (_, l) => l.customer_name ?? '—' },
          { title: 'Branch', render: (_, l) => branchName(l.branch_id) },
          { title: 'Days behind', align: 'right', render: (_, l) => l.days_in_arrears },
          { title: 'Outstanding', align: 'right', render: (_, l) => <Money amount={l.outstanding} currency={l.product.currency} /> },
          {
            title: 'Write-off',
            render: (_, l) =>
              l.write_off_proposed_by ? (
                <Tag color="magenta">Proposed by {staffName(l.write_off_proposed_by)}: waiting for an admin</Tag>
              ) : (
                <Tag>Not proposed</Tag>
              ),
          },
        ]}
      />
    </Card>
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

  return (
    <>
      <PageHeader
        title="Loan portfolio"
        subtitle={headOffice ? (branch ? branches.branchName(branch) : 'The whole bank') : branches.branchName(me.branch_id)}
        extra={
          <>
            {headOffice && (
              <Select
                aria-label="Branch"
                style={{ width: 200, marginRight: 8 }}
                value={branch}
                onChange={setBranch}
                options={[{ value: '', label: 'Every branch' }, ...(branches.data ?? []).map((b) => ({ value: b.id, label: b.name }))]}
              />
            )}
            <Button onClick={() => void refetch()} loading={isFetching}>Refresh</Button>
          </>
        }
      />
      {error && <Alert type="error" showIcon title={errorMessage(error)} style={{ marginBottom: 16 }} />}
      {isLoading && <Skeleton active />}
      {p && (
        <>
          <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
            <Col xs={12} lg={6}>
              <Card><Statistic title="Active loans" value={p.loans} /></Card>
            </Col>
            <Col xs={12} lg={6}>
              <Card><Statistic title="Outstanding" value={formatMoney(p.outstanding, CURRENCY)} /></Card>
            </Col>
            <Col xs={12} lg={6}>
              <Card>
                <Statistic title="Provision required" value={formatMoney(p.provision, CURRENCY)} />
                {p.allowance !== undefined && (
                  <Typography.Text type="secondary">
                    Allowance in the books: {formatMoney(p.allowance, CURRENCY)}
                    {p.provisioned_for ? ` (month-end ${p.provisioned_for})` : ''}
                  </Typography.Text>
                )}
              </Card>
            </Col>
            <Col xs={12} lg={6}>
              <Card>
                <Statistic
                  title="PAR30"
                  value={formatBps(p.par30_bps)}
                  styles={{ content: p.par30_bps > 500 ? { color: '#cf1322' } : undefined }}
                />
                <Typography.Text type="secondary">{formatMoney(p.par30, CURRENCY)} more than 30 days behind</Typography.Text>
              </Card>
            </Col>
          </Row>
          <Card title="By classification" style={{ marginBottom: 16 }}>
            <Table<ClassBook>
              rowKey="classification"
              size="small"
              dataSource={rows}
              pagination={false}
              columns={[
                { title: 'Class', render: (_, c) => <ClassTag value={c.classification} /> },
                { title: 'Days behind', render: (_, c) => classInfo(c.classification).days },
                {
                  title: 'Loans',
                  align: 'right',
                  render: (_, c) => (c.loans > 0 ? <Link to={linkTo(c.classification)}>{c.loans}</Link> : 0),
                },
                { title: 'Outstanding', align: 'right', render: (_, c) => <Money amount={c.outstanding} currency={CURRENCY} /> },
                {
                  title: 'Share of the book',
                  width: 200,
                  render: (_, c) => (
                    <Progress
                      size="small"
                      percent={p.outstanding > 0 ? Math.round((c.outstanding * 1000) / p.outstanding) / 10 : 0}
                      strokeColor={{ green: '#52c41a', gold: '#faad14', orange: '#fa8c16', volcano: '#fa541c', red: '#f5222d' }[classInfo(c.classification).color]}
                    />
                  ),
                },
                { title: 'Provision rate', align: 'right', render: (_, c) => (c.loans > 0 ? formatBps(c.provision_bps) : '—') },
                { title: 'Provision', align: 'right', render: (_, c) => <Money amount={c.provision} currency={CURRENCY} /> },
              ]}
              summary={() => (
                <Table.Summary.Row>
                  <Table.Summary.Cell index={0} colSpan={2}><b>Total</b></Table.Summary.Cell>
                  <Table.Summary.Cell index={2} align="right"><b>{p.loans}</b></Table.Summary.Cell>
                  <Table.Summary.Cell index={3} align="right"><b><Money amount={p.outstanding} currency={CURRENCY} /></b></Table.Summary.Cell>
                  <Table.Summary.Cell index={4} />
                  <Table.Summary.Cell index={5} />
                  <Table.Summary.Cell index={6} align="right"><b><Money amount={p.provision} currency={CURRENCY} /></b></Table.Summary.Cell>
                </Table.Summary.Row>
              )}
            />
          </Card>
          <LossLoans branch={headOffice ? branch : ''} />
        </>
      )}
    </>
  )
}
