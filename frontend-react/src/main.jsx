import React from 'react'
import ReactDOM from 'react-dom/client'
import App from './App.jsx'
import './index.css'
import logoImg from './assets/DockerCopilot-logo.png'

// 设置浏览器 favicon
const setFavicon = () => {
  // 移除现有的 favicon
  const existingFavicon = document.querySelector("link[rel*='icon']")
  if (existingFavicon) {
    existingFavicon.remove()
  }

  // 创建新的 favicon link
  const link = document.createElement('link')
  link.type = 'image/png'
  link.rel = 'icon'
  link.href = logoImg

  // 添加到 head
  document.head.appendChild(link)
}

// 注册 Service Worker
const registerServiceWorker = () => {
  if ('serviceWorker' in navigator) {
    window.addEventListener('load', () => {
      navigator.serviceWorker.register('/sw.js')
        .then(registration => {
          console.log('Service Worker registered:', registration)
        })
        .catch(error => {
          console.log('Service Worker registration failed:', error)
        })
    })
  }
}

// 仅主屏幕独立应用限制页面缩放，普通浏览器保留无障碍缩放和原有 viewport。
if (window.matchMedia('(display-mode: standalone)').matches || navigator.standalone === true) {
  const viewport = document.querySelector('meta[name="viewport"]')
  if (viewport) viewport.content += ', maximum-scale=1, user-scalable=no'
  // 允许单指滚动；不把双指或双击解释为页面缩放手势。
  document.documentElement.style.touchAction = 'pan-x pan-y'
}

// 在应用启动时设置 favicon
setFavicon()

// 注册 Service Worker
registerServiceWorker()

ReactDOM.createRoot(document.getElementById('root')).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
)