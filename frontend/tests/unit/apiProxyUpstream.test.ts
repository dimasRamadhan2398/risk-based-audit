// @vitest-environment node
import { describe, expect, it } from 'vitest'
import {
  API_PROXY_ROUTES,
  ApiProxyConfigError,
  ApiProxyPathError,
  matchProxyRoute,
  parseProxyBase,
  resolveProxyBase,
  resolveUpstreamUrl,
  shouldStreamRequestBody,
  type ApiProxyDefaults
} from '~/server/utils/apiProxy'

// Build-time values from .env.production.
const PROD_DEFAULTS: ApiProxyDefaults = {
  api: 'http://kong:8080/api/v1/**',
  analytics: 'http://kong:8080/api/analytics/**',
  pythonAi: 'http://python-ai:8000/**',
  uploads: 'http://kong:8080/uploads/**'
}

// What scripts/templates/docker-compose.tenant.yml.tpl renders for slug "acme".
const TENANT_ENV = {
  API_BASE_URL_SERVER: 'http://kong-acme:8080/api/v1/**',
  ANALYTICS_API_BASE_URL_SERVER: 'http://kong-acme:8080/api/analytics/**',
  PYTHON_AI_BASE_URL_SERVER: 'http://kong-acme:8080/api/python-ai/**',
  UPLOADS_BASE_URL_SERVER: 'http://kong-acme:8080/uploads/**'
}

const route = (key: string) => API_PROXY_ROUTES.find(r => r.key === key)!

describe('resolveUpstreamUrl with no runtime env (unchanged defaults)', () => {
  it.each([
    ['/api/v1/auth/login', 'http://kong:8080/api/v1/auth/login'],
    ['/api/v1/risks?page=2&limit=10', 'http://kong:8080/api/v1/risks?page=2&limit=10'],
    ['/api/analytics/dashboard/summary?year=2026', 'http://kong:8080/api/analytics/dashboard/summary?year=2026'],
    ['/api/python-ai/predict/anomaly', 'http://python-ai:8000/predict/anomaly'],
    ['/api/python-ai/health?x=1', 'http://python-ai:8000/health?x=1'],
    ['/uploads/evidence/file%20name.pdf', 'http://kong:8080/uploads/evidence/file%20name.pdf']
  ])('%s -> %s', (path, expected) => {
    expect(resolveUpstreamUrl(path, {}, PROD_DEFAULTS)).toBe(expected)
  })

  it('treats empty env values as unset, like the old `||` fallback', () => {
    expect(resolveUpstreamUrl('/api/v1/x', { API_BASE_URL_SERVER: '' }, PROD_DEFAULTS))
      .toBe('http://kong:8080/api/v1/x')
    expect(resolveUpstreamUrl('/api/v1/x', { API_BASE_URL_SERVER: '   ' }, PROD_DEFAULTS))
      .toBe('http://kong:8080/api/v1/x')
  })
})

describe('resolveUpstreamUrl with runtime env (tenant stacks)', () => {
  it('runtime env overrides the build-time default for every prefix', () => {
    expect(resolveUpstreamUrl('/api/v1/auth/login', TENANT_ENV, PROD_DEFAULTS))
      .toBe('http://kong-acme:8080/api/v1/auth/login')
    expect(resolveUpstreamUrl('/api/analytics/kpi?y=1', TENANT_ENV, PROD_DEFAULTS))
      .toBe('http://kong-acme:8080/api/analytics/kpi?y=1')
    expect(resolveUpstreamUrl('/api/python-ai/predict', TENANT_ENV, PROD_DEFAULTS))
      .toBe('http://kong-acme:8080/api/python-ai/predict')
    expect(resolveUpstreamUrl('/uploads/a/b.png', TENANT_ENV, PROD_DEFAULTS))
      .toBe('http://kong-acme:8080/uploads/a/b.png')
  })

  it('never doubles the path prefix', () => {
    const url = resolveUpstreamUrl('/api/v1/users/1', TENANT_ENV, PROD_DEFAULTS)!
    expect(url).not.toContain('/api/v1/api/v1')
    expect(new URL(url).pathname).toBe('/api/v1/users/1')
  })

  it('accepts targets without the /** suffix or with a trailing slash', () => {
    expect(resolveUpstreamUrl('/api/v1/x', { API_BASE_URL_SERVER: 'http://kong-acme:8080/api/v1' }, PROD_DEFAULTS))
      .toBe('http://kong-acme:8080/api/v1/x')
    expect(resolveUpstreamUrl('/api/v1/x', { API_BASE_URL_SERVER: 'http://kong-acme:8080/api/v1/' }, PROD_DEFAULTS))
      .toBe('http://kong-acme:8080/api/v1/x')
  })

  it('maps /uploads and /api/analytics to the runtime API gateway when only API_BASE_URL_SERVER is set', () => {
    const env = {
      API_BASE_URL_SERVER: 'http://kong-acme:8080/api/v1/**',
      PYTHON_AI_BASE_URL_SERVER: 'http://kong-acme:8080/api/python-ai/**'
    }
    expect(resolveUpstreamUrl('/uploads/x.pdf', env, PROD_DEFAULTS)).toBe('http://kong-acme:8080/uploads/x.pdf')
    expect(resolveUpstreamUrl('/api/analytics/k', env, PROD_DEFAULTS)).toBe('http://kong-acme:8080/api/analytics/k')
  })

  it('does not derive python-ai from the API gateway (production calls python-ai directly)', () => {
    const env = { API_BASE_URL_SERVER: 'http://kong:8080/api/v1/**' }
    expect(resolveUpstreamUrl('/api/python-ai/predict', env, PROD_DEFAULTS)).toBe('http://python-ai:8000/predict')
  })

  it('keeps production identical when its compose sets API and analytics at runtime', () => {
    const env = {
      API_BASE_URL_SERVER: 'http://kong:8080/api/v1/**',
      ANALYTICS_API_BASE_URL_SERVER: 'http://kong:8080/api/analytics/**'
    }
    expect(resolveUpstreamUrl('/uploads/x', env, PROD_DEFAULTS)).toBe('http://kong:8080/uploads/x')
    expect(resolveUpstreamUrl('/api/python-ai/p', env, PROD_DEFAULTS)).toBe('http://python-ai:8000/p')
  })

  it('fails closed on an invalid runtime value instead of falling back to the default gateway', () => {
    for (const value of ['kong-acme:8080/api/v1/**', 'ftp://kong-acme/api/v1/**', 'not a url', 'http://u:p@kong-acme:8080/api/v1/**']) {
      expect(() => resolveUpstreamUrl('/api/v1/x', { API_BASE_URL_SERVER: value }, PROD_DEFAULTS))
        .toThrow(ApiProxyConfigError)
    }
  })
})

describe('matchProxyRoute', () => {
  it('only matches whole prefixes', () => {
    expect(matchProxyRoute('/api/v1')?.route.key).toBe('api')
    expect(matchProxyRoute('/api/v1?x=1')).toMatchObject({ rest: '', query: '?x=1' })
    expect(matchProxyRoute('/api/v1x/foo')).toBeNull()
    expect(matchProxyRoute('/uploadsfoo')).toBeNull()
    expect(matchProxyRoute('/api/v2/foo')).toBeNull()
    expect(matchProxyRoute('/dashboard')).toBeNull()
    expect(matchProxyRoute('/_nuxt_icon/lucide.json')).toBeNull()
  })

  it('ignores absolute-form and empty request targets', () => {
    expect(matchProxyRoute('http://evil.example/api/v1/x')).toBeNull()
    expect(matchProxyRoute('')).toBeNull()
    expect(matchProxyRoute(undefined)).toBeNull()
  })

  it('does not treat a "/api/v1" inside the query as the path', () => {
    expect(matchProxyRoute('/dashboard?next=/api/v1/x')).toBeNull()
  })
})

describe('path traversal and host injection', () => {
  it.each([
    '/api/v1/../../admin',
    '/api/v1/..',
    '/api/v1/./users',
    '/api/v1/%2e%2e/%2e%2e/admin',
    '/api/v1/%2E%2E/x',
    '/api/v1/.%2e/x',
    '/api/v1/%2e./x',
    '/api/v1/x%2f..%2f..%2fadmin',
    '/api/v1/x%2F..',
    '/api/v1/..\\..\\admin',
    '/api/v1/x%5c..%5cadmin',
    '/api/v1/x%00',
    '/uploads/../api/v1/users',
    '/api/python-ai/../../etc/passwd'
  ])('rejects %s', (path) => {
    expect(() => resolveUpstreamUrl(path, TENANT_ENV, PROD_DEFAULTS)).toThrow(ApiProxyPathError)
  })

  it.each([
    '/api/v1//evil.example/x',
    '/api/v1/@evil.example/x',
    '/api/v1/x?@evil.example',
    '/api/v1/x?url=http://evil.example/',
    '/api/python-ai//evil.example/x',
    '/api/python-ai/@evil.example',
    '/uploads/:evil.example:80/x'
  ])('keeps the configured host for %s', (path) => {
    for (const env of [TENANT_ENV, {}]) {
      const url = new URL(resolveUpstreamUrl(path, env, PROD_DEFAULTS)!)
      const expectedHost = env === TENANT_ENV
        ? 'kong-acme:8080'
        : path.startsWith('/api/python-ai') ? 'python-ai:8000' : 'kong:8080'
      expect(url.host).toBe(expectedHost)
    }
  })

  it('allows ordinary dots in file names and ids', () => {
    expect(resolveUpstreamUrl('/uploads/report.v2..final.pdf', TENANT_ENV, PROD_DEFAULTS))
      .toBe('http://kong-acme:8080/uploads/report.v2..final.pdf')
    expect(resolveUpstreamUrl('/api/v1/media/...hidden', TENANT_ENV, PROD_DEFAULTS))
      .toBe('http://kong-acme:8080/api/v1/media/...hidden')
  })
})

describe('parseProxyBase / resolveProxyBase', () => {
  it('splits origin and base path', () => {
    expect(parseProxyBase('http://kong:8080/api/v1/**')).toEqual({ origin: 'http://kong:8080', basePath: '/api/v1' })
    expect(parseProxyBase('http://python-ai:8000/**')).toEqual({ origin: 'http://python-ai:8000', basePath: '' })
    expect(parseProxyBase('https://training.auditsphere.app/api/python-ai/**'))
      .toEqual({ origin: 'https://training.auditsphere.app', basePath: '/api/python-ai' })
  })

  it('reads the runtime env at call time, not at import time', () => {
    const env: Record<string, string | undefined> = {}
    expect(resolveProxyBase(route('api'), env, PROD_DEFAULTS).origin).toBe('http://kong:8080')
    env.API_BASE_URL_SERVER = 'http://kong-acme:8080/api/v1/**'
    expect(resolveProxyBase(route('api'), env, PROD_DEFAULTS).origin).toBe('http://kong-acme:8080')
  })

  it('throws when neither env nor default is available', () => {
    expect(() => resolveProxyBase(route('api'), {}, {})).toThrow(ApiProxyConfigError)
  })
})

describe('shouldStreamRequestBody', () => {
  it('streams uploads and large or chunked bodies', () => {
    expect(shouldStreamRequestBody({ contentType: 'multipart/form-data; boundary=x', contentLength: '120' })).toBe(true)
    expect(shouldStreamRequestBody({ contentType: 'application/octet-stream', contentLength: String(5 * 1024 * 1024) })).toBe(true)
    expect(shouldStreamRequestBody({ contentType: 'application/json', transferEncoding: 'chunked' })).toBe(true)
  })

  it('buffers small JSON bodies as before', () => {
    expect(shouldStreamRequestBody({ contentType: 'application/json', contentLength: '512' })).toBe(false)
    expect(shouldStreamRequestBody({})).toBe(false)
  })
})
