import { App as AntApp, ConfigProvider } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import type { ReactNode } from 'react'
import { BrowserRouter } from 'react-router'

// 06「检修面板」的令牌，写成 antd 主题令牌。
// 来源：docs/design/style-board-06-spec.html 第 1 节。
// 组件在深色下的实测表现见 docs/design/theme-probe-06-record.md。
//
// colorErrorBg 取的是 --panel-2：第二轮试验里三个候选都过 WCAG AAA
// （文字 13.60–14.74），这个值不引入新颜色，失败状态的斜纹底可以直接叠在它上面。
// 这一项是实施时的选择，不是规格里定死的值。
const theme = {
  token: {
    colorPrimary: '#C8FF3D',
    // 钉住 antd 从 colorPrimary 派生出来的悬停色，与 styles/global.css 的 --volt-hover 同值。
    colorPrimaryHover: '#D9FF66',
    colorTextLightSolid: '#0E1113',
    colorBgBase: '#0E1113',
    colorBgContainer: '#15191C',
    colorBgElevated: '#1C2125',
    colorText: '#E8ECEE',
    colorTextSecondary: '#A3ACB3',
    colorTextTertiary: '#6E7880',
    // 占位符（输入框提示字）原来跟着 antd 的默认派生值走，深底上几乎看不见。
    // 提到 --ink-2 这一档，登录页的「用户名/密码」占位符一起变清楚。
    colorTextPlaceholder: '#A3ACB3',
    colorTextDisabled: '#6E7880',
    colorBorder: '#667179',
    colorBorderSecondary: '#2A3136',
    colorError: '#FF3D6E',
    colorErrorBg: '#1C2125',
    colorErrorBorder: '#FF3D6E',
    borderRadius: 0,
    // 06 的控件高度是 36px / 小号 30px（规格第 2 节「按钮」）。
    controlHeight: 36,
    controlHeightSM: 30,
    // 06 的焦点环是 2px 实线 --volt。antd 6 的焦点环是 outline，
    // 宽度来自 lineWidthFocus（默认 lineWidth × 3 = 3px），颜色来自 colorPrimaryBorder
    // （默认是 colorPrimary 压暗的版本，几乎看不见）。这两个都要覆盖。
    lineWidthFocus: 2,
    colorPrimaryBorder: '#C8FF3D',
    controlOutline: '#C8FF3D',
    controlOutlineWidth: 2,
    // 06 不用模糊阴影；弹层靠 1px --line-2 描边区分层级（chat.css 里补）。
    boxShadow: 'none',
    boxShadowSecondary: 'none',
    boxShadowTertiary: 'none',
    fontFamily: "'Noto Sans SC', 'PingFang SC', 'Microsoft YaHei', system-ui, sans-serif",
  },
  components: {
    // 06 的按钮是平的，没有底边阴影。antd 默认给主按钮、危险按钮、默认按钮各一个
    // 2px 硬阴影（来自 controlOutline），这里关掉。
    Button: {
      primaryShadow: 'none',
      dangerShadow: 'none',
      defaultShadow: 'none',
    },
    // 输入框的焦点环宽度不再用组件令牌：antd 6 里 --ant-input-line-width-focus 根本没有生成，
    // 焦点环统一由 styles/global.css 的全局 !important 规则负责。
  },
}

export function AppProviders({ children }: { children: ReactNode }) {
  return (
  <ConfigProvider
    locale={zhCN}
    button={{ autoInsertSpace: false }}
    /* 06 的动效清单里明确「不要涟漪」，关掉 antd 6 的点击波纹。 */
    wave={{ disabled: true }}
    theme={theme}
  >
    <AntApp>
      <BrowserRouter>
        {children}
      </BrowserRouter>
    </AntApp>
  </ConfigProvider>
  )
}
