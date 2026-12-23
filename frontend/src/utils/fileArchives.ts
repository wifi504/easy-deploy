export const archiveFormats = ['tar.gz', 'zip', '7z'] as const
export type ArchiveFormat = typeof archiveFormats[number]

export function archiveFormat(name: string) {
  const value = name.toLowerCase().replace(/\.\d{3,}$/, '')
  if (/\.(?:tar\.gz|tgz)$/.test(value))
    return 'tar.gz'
  if (/\.(?:tar\.bz2|tbz2)$/.test(value))
    return 'tar.bz2'
  if (/\.(?:tar\.xz|txz)$/.test(value))
    return 'tar.xz'
  if (/\.r\d{2}$/.test(value))
    return 'rar'
  if (/\.z\d{2}$/.test(value))
    return 'zip'
  return value.match(/\.(tar|zip|rar|7z|gz|bz2|xz)$/)?.[1] ?? ''
}

export function archiveBaseName(name: string) {
  return name.replace(/(?:\.part\d+\.rar|\.(?:tar\.(?:gz|bz2|xz)|tgz|tbz2|txz|tar|zip|rar|7z|gz|bz2|xz)(?:\.\d{3,})?|\.[rz]\d{2})$/i, '')
}
