import type { ThemeConfig } from 'antd'

// The bank's look: "Sand", the BOT app's colours, for staff. The colours
// themselves are CSS variables in index.css; this is the name, and the
// Ant Design theme for the screens that haven't moved to shadcn/ui yet.
// "Kilele Bank" is a placeholder.
export const brand = {
  name: 'Kilele Bank',
  portalName: 'Staff portal',
  // Kept while Ant Design screens remain: they now mean ink and ember.
  green: '#181512',
  greenDark: '#181512',
  gold: '#D2783F',
} as const

export const theme: ThemeConfig = {
  token: {
    colorPrimary: '#181512',
    colorLink: '#181512',
    colorInfo: '#5B2D6B',
    colorSuccess: '#2E6B3A',
    colorWarning: '#B8602A',
    colorError: '#8E2A17',
    colorText: '#181512',
    colorTextSecondary: '#5E554C',
    colorBgLayout: '#F3EEE6',
    colorBorder: '#DDD4C7',
    colorBorderSecondary: '#EDE6DB',
    borderRadius: 12,
    borderRadiusLG: 20,
    controlHeight: 38,
    fontFamily: "'Plus Jakarta Sans', system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif",
  },
  components: {
    Button: { borderRadius: 999, borderRadiusLG: 999, borderRadiusSM: 999, primaryShadow: 'none', defaultShadow: 'none' },
    Table: { headerBg: 'transparent', headerColor: '#5E554C', headerSplitColor: 'transparent', rowHoverBg: '#FBF8F3' },
    Tag: { borderRadiusSM: 999 },
  },
}
