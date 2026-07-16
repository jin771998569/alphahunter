// Sparkline 数据：把 K 线 endpoint 包装成 close price 数组
// 调 `/v1/stocks/:tsCode/kline?period=daily&start=...&end=...` 拉最近 N 个交易日
// 取每个点的 close price → 数组
//
// 失败时返回空数组（graceful degradation：Sparkline 组件会显示空白但不报错）

import { fetchKLine } from './market'

/** 默认拉取 60 个交易日（约 3 个月） */
const DEFAULT_POINTS = 60

/** 用 daily 频次拉时，1.5x 系数保证过滤掉周末/节假日后还有足够点 */
const TIME_MULTIPLIER = 1.5

function formatDate(d: Date): string {
  // 用本地日期格式 YYYY-MM-DD，避免 toISOString 的时区偏移
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

export async function fetchSparkline(
  tsCode: string,
  points: number = DEFAULT_POINTS
): Promise<number[]> {
  if (!tsCode) return []
  const end = new Date()
  const start = new Date()
  start.setDate(start.getDate() - Math.ceil(points * TIME_MULTIPLIER))

  try {
    const resp = await fetchKLine(tsCode, {
      freq: 'daily',
      start: formatDate(start),
      end: formatDate(end),
    })
    const closes = (resp.points ?? [])
      .map((p) => p.close ?? 0)
      .filter((c) => c > 0)
    // 截取最后 N 个点（start 可能拉到更早的数据）
    return closes.slice(-points)
  } catch {
    // 网络/服务端错误：返回空数组，UI 上 Sparkline 组件会显示空白
    return []
  }
}

/** 同步生成 dev 占位 sparkline（仅供测试 / 离线场景使用）
 *  使用确定性 seed 算法，每次输入相同 code 输出相同序列
 */
export function generateDevSparkline(seed: number, points: number = DEFAULT_POINTS): number[] {
  const out: number[] = []
  let v = 100 + (seed % 13) * 0.3
  for (let i = 0; i < points; i++) {
    v += (Math.sin(i * 0.3 + seed) + Math.cos(i * 0.17)) * 0.4
    out.push(parseFloat(v.toFixed(2)))
  }
  return out
}
