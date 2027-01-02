const imageLimit = 5 * 1024 * 1024
const imageTypes = new Set(['image/jpeg', 'image/png', 'image/webp'])

export function validImage(file: File) {
  const supported = file.type ? imageTypes.has(file.type) : /\.(jpe?g|png|webp)$/i.test(file.name)
  return supported && file.size > 0 && file.size <= imageLimit
}
