import { createContext, useContext, useState, useEffect, useRef, useCallback } from 'react'

const TaskContext = createContext(null)
const hiddenKey = 'docker_copilot_hidden_task_runs_v1'

// 定时任务会复用 ID；记录已清除的执行批次，而不是永久屏蔽该 ID。
function taskRunKey(t) {
  return JSON.stringify([t.id, t.startedAt || 0])
}

function readHidden() {
  try {
    const keys = JSON.parse(localStorage.getItem(hiddenKey) || '[]')
    return new Set(Array.isArray(keys) ? keys.filter(k => typeof k === 'string') : [])
  } catch {
    return new Set()
  }
}

// 任务中心全局上下文：通过 SSE 实时接收后端「全部后台任务」列表，
// 覆盖容器更新/恢复/镜像拉取/Compose/定时更新/镜像清理等所有任务。
// - addTask：本地乐观占位（SSE 数据到达后自动合并/覆盖）；
// - dismissTasks：仅在本浏览器持久化已清除的完成任务，不改动后端历史。
export function TaskProvider({ children }) {
  const [remoteTasks, setRemoteTasks] = useState([]) // 来自 SSE 的后端任务
  const [localTasks, setLocalTasks] = useState([])   // 本地乐观占位（尚未被后端确认）
  const [hidden, setHidden] = useState(readHidden)
  const doneCbRef = useRef({}) // 任务完成回调
  const remoteTasksRef = useRef([]) // 保留最新任务快照，处理 SSE 比提交响应先到的情况

  const addTask = useCallback(({ id, title, onDone }) => {
    if (!id) return
    if (onDone) {
      const finished = remoteTasksRef.current.find(t => t.id === id && t.isDone)
      if (finished) {
        // 注册时任务已完成，立即通知调用方，不等待下一帧 SSE。
        delete doneCbRef.current[id]
        try { onDone(finished) } catch (e) { console.error('任务完成回调失败:', e) }
      } else {
        doneCbRef.current[id] = onDone
      }
    }
    setLocalTasks(prev => remoteTasksRef.current.some(t => t.id === id) || prev.some(t => t.id === id) ? prev
      : [...prev, { id, title: title || '后台任务', percentage: 0, message: '排队中', isDone: false, failed: false }])
  }, [])

  const dismissTasks = useCallback((items) => {
    const keys = items.filter(t => t.isDone).map(taskRunKey)
    if (!keys.length) return
    // 合并其他标签页已写入的记录；同一批清除只同步写一次，立即刷新也不会丢失。
    const next = readHidden()
    for (const key of hidden) next.add(key)
    for (const key of keys) next.add(key)
    try { localStorage.setItem(hiddenKey, JSON.stringify([...next])) } catch {
      // 存储不可写时，至少在当前页面保持隐藏。
    }
    setHidden(next)
  }, [hidden])

  // 建立 SSE 连接，接收后端全部任务列表
  useEffect(() => {
    const token = localStorage.getItem('docker_copilot_token') || ''
    const base =
      (typeof window !== 'undefined' && window.__API_BASE_URL) ||
      localStorage.getItem('api_base_url') ||
      (typeof window !== 'undefined' ? `${window.location.protocol}//${window.location.host}` : '')
    const url = `${base}/api/progress/stream?token=${encodeURIComponent(token)}`
    const es = new EventSource(url)

    es.onmessage = (ev) => {
      try {
        const arr = JSON.parse(ev.data) // TaskProgress[]
        const mapped = (arr || []).map(d => ({
          id: d.taskID,
          title: d.name || taskTypeLabel(d.taskType) || '后台任务',
          percentage: d.percentage ?? 0,
          message: d.message || '',
          detailMsg: d.detailMsg || '',
          isDone: !!d.isDone,
          failed: !!d.failed,
          canceled: !!d.canceled,
          taskType: d.taskType || '',
          startedAt: d.startedAt || 0,
          endedAt: d.endedAt || 0,
          // 镜像分层进度（仅拉取类任务有值），供任务中心展开显示
          layers: Array.isArray(d.layers) ? d.layers : [],
          // 可更新镜像清单（仅「检查镜像更新」任务完成时有值），供任务中心展开显示
          updatableImages: Array.isArray(d.updatableImages) ? d.updatableImages : [],
        }))
        remoteTasksRef.current = mapped
        for (const t of mapped) {
          const cb = doneCbRef.current[t.id]
          if (t.isDone && cb) {
            // 首次收到就可能已完成；先删除保证后续 SSE 不会重复调用。
            delete doneCbRef.current[t.id]
            try { cb(t) } catch (e) { console.error('任务完成回调失败:', e) }
          }
        }
        setRemoteTasks(mapped)
        setLocalTasks(prev => prev.filter(l => !mapped.some(m => m.id === l.id)))
      } catch (e) {
        console.error('解析任务列表失败:', e)
      }
    }

    return () => es.close()
  }, [])

  // 合并：后端任务 + 本地占位，过滤被隐藏的，按开始时间倒序
  const tasks = [...remoteTasks, ...localTasks]
    .filter(t => !hidden.has(taskRunKey(t)))
    .sort((a, b) => (b.startedAt || 0) - (a.startedAt || 0))

  return (
    <TaskContext.Provider value={{ tasks, addTask, dismissTasks }}>
      {children}
    </TaskContext.Provider>
  )
}

// 任务类型 -> 中文标签（后端未给 name 时兜底）
function taskTypeLabel(type) {
  const map = {
    container_update: '容器更新',
    container_restore: '容器恢复',
    image_pull: '镜像拉取',
    compose_action: 'Compose 操作',
    scheduled_update: '定时更新',
    image_prune: '镜像清理',
    image_check: '检查镜像更新',
    backup: '数据备份',
  }
  return map[type] || ''
}

export function useTasks() {
  const ctx = useContext(TaskContext)
  if (!ctx) {
    // 未包裹 Provider 时降级为空实现，避免组件崩溃
    return { tasks: [], addTask: () => {}, dismissTasks: () => {} }
  }
  return ctx
}
