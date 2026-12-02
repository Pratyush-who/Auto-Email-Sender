import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Routes, Route } from 'react-router-dom'
import './index.css'
import App from './App.jsx'
import AutoPage from './auto/AutoPage.jsx'
import HirePage from './hire/HirePage.jsx'

createRoot(document.getElementById('root')).render(
  <StrictMode>
    <BrowserRouter>
      <Routes>
        <Route path="/" element={<App />} />
        <Route path="/auto" element={<AutoPage />} />
        <Route path="/hire" element={<HirePage />} />
      </Routes>
    </BrowserRouter>
  </StrictMode>,
)
