let lastHostDirectory = '/'

export function rememberHostDirectory(path: string) {
  lastHostDirectory = path
}

export function getLastHostDirectory() {
  return lastHostDirectory
}

export function fileURL(endpoint: string, location: string, params: Record<string, string> = {}) {
  return `/api/v1/files/${endpoint}?${new URLSearchParams({ path: location, ...params })}`
}

export async function checked(response: Response) {
  if (!response.ok) {
    const body = await response.json().catch(() => null)
    throw new Error(body?.error || (response.status === 404
      ? '文件管理接口暂不可用'
      : '文件操作失败'))
  }
  return response
}

export interface ResolvedFilePath {
  path: string
  directory: boolean
}

export async function resolvePath(location: string, signal?: AbortSignal) {
  const response = await checked(await fetch(fileURL('resolve-path', location), { signal }))
  return await response.json() as ResolvedFilePath
}

export function resolvedPathQuery(target: ResolvedFilePath) {
  if (target.directory)
    return { path: target.path }
  const slash = target.path.lastIndexOf('/')
  return {
    path: target.path.slice(0, slash) || '/',
    focus: target.path.slice(slash + 1),
  }
}
