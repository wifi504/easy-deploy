export interface User {
  id: number
  username: string
}

interface Credentials {
  code?: string
  username: string
  password: string
}

export class AuthResponseError extends Error {
  constructor(public status: number, message: string) {
    super(message)
  }
}

async function request(path: string, method = 'GET', credentials?: Credentials) {
  const response = await fetch(`/api/v1/auth/${path}`, {
    method,
    headers: credentials
      ? { 'Content-Type': 'application/json' }
      : undefined,
    body: credentials
      ? JSON.stringify(credentials)
      : undefined,
  })
  if (!response.ok) {
    const problem = await response.json().catch(() => null)
    throw new AuthResponseError(response.status, problem?.error ?? '认证请求失败，请确认后端已更新并运行。')
  }
  return response
}

export const auth = {
  status: async (): Promise<{ setupRequired: boolean, user: User | null, version?: string }> => (await request('status')).json(),
  setup: (credentials: Credentials) => request('setup', 'POST', credentials),
  login: async (credentials: Credentials): Promise<User> => (await request('login', 'POST', credentials)).json(),
  logout: () => request('logout', 'POST'),
}
