import type { ThemeConfig } from 'antd'

// The bank's name and colours, in one place. "Kilele Bank" is a placeholder.
export const brand = {
  name: 'Kilele Bank',
  portalName: 'Staff Portal',
  green: '#0B6E4F',
  greenDark: '#085239',
  gold: '#F2A900',
} as const

export const theme: ThemeConfig = {
  token: {
    colorPrimary: brand.green,
    colorLink: brand.green,
    colorInfo: brand.green,
    colorWarning: brand.gold,
    borderRadius: 6,
    fontFamily:
      "Inter, system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif",
  },
  components: {
    Layout: { siderBg: brand.greenDark, triggerBg: brand.green, headerBg: '#ffffff' },
    Menu: {
      darkItemBg: brand.greenDark,
      darkSubMenuItemBg: brand.greenDark,
      darkItemSelectedBg: brand.gold,
      darkItemSelectedColor: '#1f1f1f',
    },
  },
}
