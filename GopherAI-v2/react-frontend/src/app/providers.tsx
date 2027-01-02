import { App as AntApp, ConfigProvider } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import type { ReactNode } from 'react'

const theme = {
  token: {
    colorPrimary: '#C3FB3A', colorPrimaryHover: '#D2FC70', colorPrimaryActive: '#C3FB3A',
    colorTextLightSolid: '#101010', colorBgBase: '#101010', colorBgContainer: '#191919',
    colorBgElevated: '#232323', colorText: '#F1F1EF', colorTextSecondary: '#BBBBBB',
    colorTextTertiary: '#999999', colorTextPlaceholder: '#999999', colorTextDisabled: '#999999',
    colorBorder: '#787878', colorBorderSecondary: 'rgb(255 255 255 / 8%)',
    colorError: '#ECA1A1', colorErrorBg: '#232323', colorErrorBorder: 'transparent',
    colorInfo: '#C3FB3A', colorSuccess: '#C3FB3A', colorWarning: '#BBBBBB',
    colorLink: '#C3FB3A', colorLinkHover: '#D2FC70',
    borderRadius: 8, controlHeight: 40, controlHeightSM: 32,
    lineWidthFocus: 2, colorPrimaryBorder: '#C3FB3A', controlOutline: '#C3FB3A',
    boxShadow: 'none', boxShadowSecondary: 'none', boxShadowTertiary: 'none',
    fontFamily: 'var(--font-sans)',
  },
  components: {
    Button: { primaryShadow: 'none', dangerShadow: 'none', defaultShadow: 'none' },
  },
}

export function AppProviders({ children }: { children: ReactNode }) {
  return (
    <ConfigProvider locale={zhCN} button={{ autoInsertSpace: false }} wave={{ disabled: true }} theme={theme}>
      <AntApp>{children}</AntApp>
    </ConfigProvider>
  )
}
