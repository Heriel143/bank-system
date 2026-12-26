import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { api } from '../api'
import type { Account, Customer } from '../api/types'
import { errorMessage } from '../lib/errors'
import { fullName } from '../lib/format'
import { formatMoney } from '../lib/money'
import { notify } from '../lib/notify'
import { ChoiceList, FormDialog } from './forms'
import { CopyText } from './kit'
import { Button } from './ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from './ui/dialog'

/** OpenAccountButton opens an account for an active customer, at the branch. */
export function OpenAccountButton({ customer }: { customer: Customer }) {
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [product, setProduct] = useState<string>()
  const [problem, setProblem] = useState<string>()
  const [opened, setOpened] = useState<Account | null>(null)
  const products = useQuery({ queryKey: ['products'], queryFn: api.products, enabled: open, staleTime: 5 * 60_000 })

  const create = useMutation({
    mutationFn: (productId: string) => api.openAccount(customer.id, productId),
    onSuccess: (a) => {
      setOpen(false)
      setOpened(a)
      void queryClient.invalidateQueries({ queryKey: ['accounts', customer.id] })
      void queryClient.invalidateQueries({ queryKey: ['dashboard'] })
    },
    onError: (err) => notify.error(errorMessage(err)),
  })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!product) return setProblem('Choose a product')
    create.mutate(product)
  }

  return (
    <>
      <Button
        disabled={customer.status !== 'active'}
        onClick={() => {
          setProduct(undefined)
          setProblem(undefined)
          setOpen(true)
        }}
      >
        <Plus aria-hidden="true" /> Open account
      </Button>
      <FormDialog
        open={open}
        onOpenChange={setOpen}
        title={`Open an account for ${fullName(customer)}`}
        okText="Open account"
        busy={create.isPending}
        onSubmit={submit}
      >
        {products.isLoading && <p className="m-0 text-muted-foreground">Loading products…</p>}
        <ChoiceList
          name="product_id"
          label="Product"
          value={product}
          onChange={(v) => {
            setProduct(v)
            setProblem(undefined)
          }}
          options={(products.data ?? []).map((p) => ({
            value: p.id,
            title: p.name,
            detail: `${p.currency} · ${p.type} · minimum balance ${formatMoney(p.min_balance, p.currency)}${
              p.interest_rate_bps > 0 ? ` · ${(p.interest_rate_bps / 100).toFixed(2)}% interest` : ''
            }`,
          }))}
        />
        {problem && (
          <p role="alert" className="m-0 text-xs font-medium text-destructive">
            {problem}
          </p>
        )}
      </FormDialog>
      <Dialog open={opened !== null} onOpenChange={(o) => !o && setOpened(null)}>
        <DialogContent className="rounded-lg">
          <DialogHeader>
            <DialogTitle>Account opened</DialogTitle>
            <DialogDescription>
              {opened?.product.name} for {fullName(customer)}. Account number:
            </DialogDescription>
          </DialogHeader>
          {opened && <CopyText text={opened.account_number} className="text-2xl font-semibold" />}
          <DialogFooter>
            <Button onClick={() => setOpened(null)}>Done</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
