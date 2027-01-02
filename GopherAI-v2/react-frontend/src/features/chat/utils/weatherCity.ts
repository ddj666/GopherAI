// Compare only known aliases. Keep the original target for display and dispatch.
export const aliases: ReadonlySet<string> = new Set('北京 上海 天津 重庆 杭州 宁波 湖州 温州 绍兴 南京 苏州 无锡 成都 西安 武汉 深圳 广州 珠海 佛山 济南 青岛 郑州 长沙 厦门 福州 昆明 贵阳 合肥 大连 沈阳 南昌 南宁 太原 西宁 兰州 哈尔滨 长春 海口 石家庄 拉萨 乌鲁木齐 银川 呼和浩特 东莞'.split(' '))

export function weatherCityKey(city: string) {
  const name = city.trim().replace(/\s+/g, ' ').toLowerCase()
  const base = name.slice(0, -1)
  return name.endsWith('市') && aliases.has(base) ? base : name
}
