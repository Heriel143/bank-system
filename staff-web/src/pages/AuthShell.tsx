import { AuditOutlined } from '@ant-design/icons'
import { Card, Typography } from 'antd'
import type { ReactNode } from 'react'
import { brand } from '../theme'

/** AuthShell frames the sign-in and password pages in the bank's colours. */
export function AuthShell({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div
      style={{
        minHeight: '100vh',
        display: 'grid',
        placeItems: 'center',
        padding: 16,
        background: `linear-gradient(135deg, ${brand.green} 0%, ${brand.greenDark} 100%)`,
      }}
    >
      <div style={{ width: '100%', maxWidth: 400 }}>
        <div style={{ textAlign: 'center', color: '#fff', marginBottom: 24 }}>
          <AuditOutlined style={{ fontSize: 40, color: brand.gold }} />
          <Typography.Title level={2} style={{ color: '#fff', margin: '8px 0 0' }}>
            {brand.name}
          </Typography.Title>
          <Typography.Text style={{ color: 'rgba(255,255,255,0.8)' }}>{brand.portalName}</Typography.Text>
        </div>
        <Card style={{ borderTop: `4px solid ${brand.gold}` }}>
          <Typography.Title level={4} style={{ marginTop: 0 }}>
            {title}
          </Typography.Title>
          {children}
        </Card>
      </div>
    </div>
  )
}
