import { lazy, Suspense } from 'react'
import { Navigate, Outlet, Route, Routes } from 'react-router'
import { getToken } from '../shared/api/credentials'
import { LoginPage } from '../pages/LoginPage'

const ChatPage = lazy(() => import('../pages/ChatPage'))

function RequireLogin() {
  return getToken() ? <Outlet /> : <Navigate to="/login" replace />
}

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route element={<RequireLogin />}>
        <Route index element={<Navigate to="/ai-chat" replace />} />
        <Route path="/menu" element={<Navigate to="/ai-chat" replace />} />
        <Route
          path="/ai-chat"
          element={<Suspense fallback={<p role="status">正在打开聊天…</p>}><ChatPage /></Suspense>}
        />
        <Route path="/image-recognition" element={<Navigate to="/ai-chat" replace />} />
      </Route>
      <Route path="*" element={<Navigate to="/login" replace />} />
    </Routes>
  )
}
