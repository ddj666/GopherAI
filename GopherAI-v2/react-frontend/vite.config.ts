import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [
    react(),
    {
      name: 'fontsource-woff2',
      enforce: 'pre',
      apply: 'build',
      transform(css, id) {
        if (!id.includes('/@fontsource/') || !id.endsWith('.css')) return
        // 只移除同一字形文件的旧格式后备，保留独立字体和 unicode-range。
        return css.replace(
          /(url\(([^)]+)\.woff2\) format\('woff2'\)),\s*url\(\2\.woff\) format\('woff'\)/g,
          '$1',
        )
      },
    },
  ],
  build: {
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            { name: 'react-vendor', test: /node_modules[\\/](react|react-dom|react-router|scheduler)[\\/]/, priority: 30 },
            { name: 'antd-vendor', test: /node_modules[\\/]antd[\\/]es[\\/](app|button|config-provider|input|modal|tooltip)[\\/]/, priority: 20 },
            { name: 'antd-x', test: /node_modules[\\/]@ant-design[\\/]x[\\/]/ },
          ],
        },
      },
    },
  },
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      '^/api(?:/|$)': {
        target: 'http://localhost:9090',
        changeOrigin: true,
        rewrite: (path) => path.replace(/^\/api/, '/api/v1'),
      },
    },
  },
  preview: {
    port: 4173,
    strictPort: true,
  },
})
