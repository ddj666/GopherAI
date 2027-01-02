import { weatherCityKey } from './weatherCity.ts'
import type { Turn } from './chatMessages'
import type { Recovery } from './recovery'

// Keep historical tool input within the same city syntax as weather.ParseArguments.
const unresolved = new Set(['这里', '那里', '这儿', '那儿', '当地', '本地', '当前位置', '所在城市', '该城市', '该市',
  '这个城市', '那个城市', 'here', 'there'])
const weatherErrors = new Set(['timeout', 'not_started', 'unavailable'])
const oldWeatherErrors = new Set(['工具调用超时。', '工具阶段时间不足，未能开始查询。', '暂时查不到该城市的实时天气。'])

export function weatherRecovery({ question, answer }: Turn): Recovery[] {
  const actions: Recovery[] = []
  // Successful or disallowed calls take precedence, regardless of step order.
  const cities = new Map<string, string>()
  const excluded = new Set<string>()
  for (const step of answer?.steps ?? question?.steps ?? []) {
    if (step.name !== 'get_weather') continue
    const city = step.input?.trim().replace(/\s+/g, ' ')
    if (!city || [...city].length > 80 || !/\p{L}/u.test(city) || /[^\p{L}\p{M} ·.'’-]/u.test(city)) continue
    const key = weatherCityKey(city)
    if (unresolved.has(key)) continue
    const retryable = step.status === 'failed' && (step.errorCode === undefined
      ? oldWeatherErrors.has(step.output) : weatherErrors.has(step.errorCode))
    if (!retryable) excluded.add(key)
    else if (!cities.has(key)) cities.set(key, city)
  }
  for (const [key, city] of cities) {
    if (!excluded.has(key)) {
      actions.push({ action: 'weather', city, text: city + '天气暂不可用。', label: '重新查询' + city })
    }
  }
  return actions
}
