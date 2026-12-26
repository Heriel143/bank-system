import { useQuery } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api } from '../api'
import type { KycDocument } from '../api/types'
import { formatDateTime, label } from '../lib/format'
import { ErrorAlert, Spinner } from './kit'
import { Tabs, TabsContent, TabsList, TabsTrigger } from './ui/tabs'

/** useObjectUrl makes a URL for a blob while it's shown, and frees it after. */
function useObjectUrl(blob?: Blob): string | null {
  const [url, setUrl] = useState<string | null>(null)
  useEffect(() => {
    if (!blob) return
    const u = URL.createObjectURL(blob)
    // The URL is an outside resource, made and freed with the blob it points at.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setUrl(u)
    return () => {
      URL.revokeObjectURL(u)
      setUrl(null)
    }
  }, [blob])
  return url
}

function DocumentView({ customerId, doc }: { customerId: string; doc: KycDocument }) {
  // Documents are sent with the token, so they're fetched as blobs, not linked.
  const { data, isLoading, error } = useQuery({
    queryKey: ['document', customerId, doc.id],
    queryFn: () => api.documentBlob(customerId, doc.id),
    staleTime: Infinity,
    gcTime: 60_000,
  })
  const url = useObjectUrl(data)

  if (isLoading) return <Spinner className="m-12 flex justify-center" label="Loading the document" />
  if (error) return <ErrorAlert error={error} />
  if (!url) return null
  const type = data?.type || doc.content_type
  return (
    <div>
      <p className="m-0 text-xs text-muted-foreground">
        {type} · {(doc.size_bytes / 1024).toFixed(0)} KiB · uploaded {formatDateTime(doc.uploaded_at)}
      </p>
      <div className="mt-2 rounded-md bg-background p-2 text-center">
        {type.startsWith('image/') ? (
          <a href={url} target="_blank" rel="noreferrer">
            <img src={url} alt={label(doc.doc_type)} className="mx-auto max-h-[560px] object-contain" />
          </a>
        ) : type === 'application/pdf' ? (
          <iframe src={url} title={label(doc.doc_type)} className="h-[600px] w-full border-0" />
        ) : (
          <a href={url} download className="inline-flex items-center gap-2 font-semibold">
            <Download className="size-4" aria-hidden="true" /> Download
          </a>
        )}
      </div>
    </div>
  )
}

export function DocumentViewer({ customerId, documents }: { customerId: string; documents: KycDocument[] }) {
  if (documents.length === 0) return <p className="m-0 py-6 text-center text-muted-foreground">No documents uploaded</p>
  return (
    <Tabs defaultValue={documents[0].id}>
      <TabsList className="h-auto flex-wrap rounded-full">
        {documents.map((d) => (
          <TabsTrigger key={d.id} value={d.id} className="rounded-full">
            {label(d.doc_type)}
          </TabsTrigger>
        ))}
      </TabsList>
      {documents.map((d) => (
        <TabsContent key={d.id} value={d.id}>
          <DocumentView customerId={customerId} doc={d} />
        </TabsContent>
      ))}
    </Tabs>
  )
}
