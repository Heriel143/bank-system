import { FileOutlined } from '@ant-design/icons'
import { useQuery } from '@tanstack/react-query'
import { Alert, Empty, Image, Spin, Tabs, Typography } from 'antd'
import { useEffect, useState } from 'react'
import { api } from '../api'
import type { KycDocument } from '../api/types'
import { errorMessage } from '../lib/errors'
import { formatDateTime, label } from '../lib/format'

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

  if (isLoading) return <Spin style={{ display: 'block', margin: 48 }} />
  if (error) return <Alert type="error" showIcon title={errorMessage(error)} />
  if (!url) return null
  const type = data?.type || doc.content_type
  return (
    <div>
      <Typography.Text type="secondary" style={{ fontSize: 12 }}>
        {type} · {(doc.size_bytes / 1024).toFixed(0)} KiB · uploaded {formatDateTime(doc.uploaded_at)}
      </Typography.Text>
      <div style={{ marginTop: 8, background: '#f5f5f5', borderRadius: 6, padding: 8, textAlign: 'center' }}>
        {type.startsWith('image/') ? (
          <Image src={url} alt={label(doc.doc_type)} style={{ maxHeight: 560, objectFit: 'contain' }} />
        ) : type === 'application/pdf' ? (
          <iframe src={url} title={label(doc.doc_type)} style={{ width: '100%', height: 600, border: 0 }} />
        ) : (
          <a href={url} download>
            <FileOutlined /> Download
          </a>
        )}
      </div>
    </div>
  )
}

export function DocumentViewer({ customerId, documents }: { customerId: string; documents: KycDocument[] }) {
  if (documents.length === 0) return <Empty description="No documents uploaded" />
  return (
    <Tabs
      items={documents.map((d) => ({
        key: d.id,
        label: label(d.doc_type),
        children: <DocumentView customerId={customerId} doc={d} />,
      }))}
    />
  )
}
