// @ts-nocheck
import { describe, it, expect, beforeEach, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useAuthStore } from '~/stores/auth'

// Mock $fetch
vi.mock('#app', () => ({
  useRuntimeConfig: () => ({
    public: {
      apiBase: 'http://localhost:8080/api/v1'
    }
  }),
  useCookie: vi.fn(() => ({
    value: null
  })),
  navigateTo: vi.fn()
}))

global.$fetch = vi.fn()

describe('Auth Store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('should initialize with default state', () => {
    const store = useAuthStore()

    expect(store.user).toBeNull()
    expect(store.token).toBeNull()
    expect(store.isAuthenticated).toBe(false)
  })

  it('should login successfully', async () => {
    const store = useAuthStore()
    const mockResponse = {
      user: { id: '1', email: 'test@example.com', fullName: 'Test User' },
      token: 'mock-token'
    }

    vi.mocked($fetch).mockResolvedValueOnce(mockResponse)

    await store.login({ email: 'test@example.com', password: 'password' })

    // The session user is normalised: the API fields plus defaults for avatarUrl and mustChangePassword.
    expect(store.user).toEqual({ ...mockResponse.user, avatarUrl: '', mustChangePassword: false })
    expect(store.token).toBe(mockResponse.token)
    expect(store.isAuthenticated).toBe(true)
  })

  it('should logout successfully', async () => {
    const store = useAuthStore()
    store.user = { id: '1', email: 'test@example.com', fullName: 'Test User' } as any
    store.token = 'mock-token'
    store.isAuthenticated = true

    await store.logout()

    expect(store.user).toBeNull()
    expect(store.token).toBeNull()
    expect(store.isAuthenticated).toBe(false)
  })

  it('clears lingering auth-user cookie and localStorage when auth-token is missing in fetchUser', async () => {
    const prevUseCookie = global.useCookie
    const prevWindow = global.window
    const cookies: Record<string, any> = {
      'auth-token': null,
      'auth-user': JSON.stringify({ id: '1', username: 'admin', roles: ['ADMIN'] })
    }
    const ls: Record<string, string> = {
      'auth-user': '{"id":"1","roles":["ADMIN"]}',
      'user': '{"id":"1","roles":["ADMIN"]}'
    }
    global.useCookie = vi.fn((name: string) => ({
      get value() { return cookies[name] ?? null },
      set value(v: any) { cookies[name] = v }
    }))
    global.window = {
      localStorage: {
        removeItem: vi.fn((k: string) => { delete ls[k] }),
        getItem: vi.fn((k: string) => ls[k] ?? null)
      }
    } as any

    try {
      const store = useAuthStore()
      store.user = { id: '1', email: 'a@b.c', fullName: 'A', roles: ['ADMIN'] } as any
      await store.fetchUser()

      expect(cookies['auth-user']).toBeNull()
      expect(cookies['auth-token']).toBeNull()
      expect(ls['auth-user']).toBeUndefined()
      expect(ls['user']).toBeUndefined()
      expect(store.user).toBeNull()
      expect(store.token).toBeNull()
      expect(store.isAuthenticated).toBe(false)
      expect(store._initialized).toBe(true)
    } finally {
      global.useCookie = prevUseCookie
      global.window = prevWindow
    }
  })
})
