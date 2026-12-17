/**
 * Upstream resolution and path mapping for the same-origin API proxy
 * (server/middleware/api-proxy.ts).
 *
 * The proxy targets are read from the environment at RUNTIME, not baked in at
 * build time: one prebuilt .output is shipped to every tenant stack, and each
 * stack must reach its own Kong. A build-time target would send every tenant's
 * traffic to whatever host the build machine was configured for (production).
 *
 * Kept free of Nitro/h3 imports so it can be unit tested directly.
 */

export type ApiProxyKey = 'api' | 'analytics' | 'pythonAi' | 'uploads'

export type ApiProxyDefaults = Record<ApiProxyKey, string>

export interface ApiProxyRoute {
  key: ApiProxyKey
  /** Same-origin path prefix the browser calls. */
  prefix: string
  /** Runtime env var holding the upstream, e.g. `http://kong-acme:8080/api/v1/**`. */
  envVar: string
  /**
   * When the route's own env var is unset but API_BASE_URL_SERVER is set, reuse that
   * gateway's origin. In every deployment these paths live on the same Kong as
   * /api/v1, so a stack that only sets the API target never falls back to the
   * build-time (production) gateway for them.
   */
  sameGatewayAsApi: boolean
}

export const API_PROXY_ROUTES: readonly ApiProxyRoute[] = [
  { key: 'api', prefix: '/api/v1', envVar: 'API_BASE_URL_SERVER', sameGatewayAsApi: false },
  { key: 'analytics', prefix: '/api/analytics', envVar: 'ANALYTICS_API_BASE_URL_SERVER', sameGatewayAsApi: true },
  // Not derived from the API gateway: production talks to python-ai:8000 directly
  // (prefix stripped), tenants go through their Kong's /api/python-ai route.
  { key: 'pythonAi', prefix: '/api/python-ai', envVar: 'PYTHON_AI_BASE_URL_SERVER', sameGatewayAsApi: false },
  { key: 'uploads', prefix: '/uploads', envVar: 'UPLOADS_BASE_URL_SERVER', sameGatewayAsApi: true }
]

export interface ProxyBase {
  /** Scheme, host and port only, e.g. `http://kong:8080`. */
  origin: string
  /** Path the route prefix maps onto, without trailing slash ('' for the root). */
  basePath: string
}

/** The configured upstream is unusable. The proxy fails closed rather than fall back. */
export class ApiProxyConfigError extends Error {
  override name = 'ApiProxyConfigError'
}

/** The request path is not safe to forward (traversal, encoded separators...). */
export class ApiProxyPathError extends Error {
  override name = 'ApiProxyPathError'
}

/**
 * Parse an upstream value in the `.../**` form the routeRules proxy used
 * (`http://kong:8080/api/v1/**`). A value without the `/**` suffix is accepted and
 * means the same thing: the route prefix is replaced by the value's path, never
 * appended to it.
 */
export function parseProxyBase(value: string, source = 'proxy target'): ProxyBase {
  let raw = value.trim()
  if (raw.endsWith('/**')) raw = raw.slice(0, -3)

  let url: URL
  try {
    url = new URL(raw)
  } catch {
    throw new ApiProxyConfigError(`${source} is not a valid URL: ${JSON.stringify(value)}`)
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') {
    throw new ApiProxyConfigError(`${source} must be http(s): ${JSON.stringify(value)}`)
  }
  if (url.username || url.password || url.search || url.hash) {
    throw new ApiProxyConfigError(`${source} must not carry credentials, a query or a fragment: ${JSON.stringify(value)}`)
  }
  return { origin: url.origin, basePath: url.pathname.replace(/\/+$/, '') }
}

type Env = Record<string, string | undefined>

const envValue = (env: Env, name: string): string | undefined => {
  const value = env[name]
  return value && value.trim() ? value : undefined
}

/**
 * Upstream for a route: the runtime env var if set, else (for /api/analytics and
 * /uploads) the runtime API gateway, else the build-time default.
 * A set-but-invalid value throws instead of falling back, so a typo in a tenant's
 * compose file can never route that tenant to the default (production) gateway.
 */
export function resolveProxyBase(route: ApiProxyRoute, env: Env, defaults: Partial<ApiProxyDefaults>): ProxyBase {
  const own = envValue(env, route.envVar)
  if (own) return parseProxyBase(own, route.envVar)

  if (route.sameGatewayAsApi) {
    const api = envValue(env, 'API_BASE_URL_SERVER')
    if (api) return { origin: parseProxyBase(api, 'API_BASE_URL_SERVER').origin, basePath: route.prefix }
  }

  const fallback = defaults[route.key]
  if (!fallback) throw new ApiProxyConfigError(`${route.envVar} is not set and no default is configured`)
  return parseProxyBase(fallback, `default for ${route.envVar}`)
}

export interface ProxyPathMatch {
  route: ApiProxyRoute
  /** Path after the prefix: '' or starting with '/'. */
  rest: string
  /** Raw query string including the leading '?', or ''. */
  query: string
}

/** Which proxied route a request path belongs to, or null if it is not proxied. */
export function matchProxyRoute(requestPath: string | undefined): ProxyPathMatch | null {
  // Origin-form request targets only. An absolute-form target (`http://host/...`)
  // never starts with '/' and is left to the app.
  if (!requestPath || !requestPath.startsWith('/')) return null

  const queryIdx = requestPath.indexOf('?')
  const pathname = queryIdx === -1 ? requestPath : requestPath.slice(0, queryIdx)
  const query = queryIdx === -1 ? '' : requestPath.slice(queryIdx)

  for (const route of API_PROXY_ROUTES) {
    if (pathname === route.prefix || pathname.startsWith(`${route.prefix}/`)) {
      return { route, rest: pathname.slice(route.prefix.length), query }
    }
  }
  return null
}

// Characters the WHATWG URL parser (used by fetch) would turn into path structure.
// eslint-disable-next-line no-control-regex
const UNSAFE_PATH_CHARS = /[\\\u0000-\u001f\u007f]|%(2f|5c|00)/i
const DOT_SEGMENT = /^(\.|%2e){1,2}$/i

/** Reject sub-paths the URL parser would normalise out of the route's prefix. */
export function assertSafeSubPath(rest: string): void {
  if (UNSAFE_PATH_CHARS.test(rest)) {
    throw new ApiProxyPathError('Encoded separators and control characters are not allowed in proxied paths')
  }
  if (rest.split('/').some(segment => DOT_SEGMENT.test(segment))) {
    throw new ApiProxyPathError('Dot segments are not allowed in proxied paths')
  }
  if (rest.includes('?') || rest.includes('#')) {
    throw new ApiProxyPathError('Unexpected query or fragment in proxied path')
  }
}

/**
 * Upstream URL for a matched request. The host always comes from the configured
 * base; the request contributes only a validated path below the base path and
 * its query string.
 */
export function buildUpstreamUrl(base: ProxyBase, match: Pick<ProxyPathMatch, 'rest' | 'query'>): string {
  assertSafeSubPath(match.rest)

  const url = new URL(`${base.origin}${base.basePath}${match.rest}${match.query}`)
  const withinBase = base.basePath === ''
    || url.pathname === base.basePath
    || url.pathname.startsWith(`${base.basePath}/`)
  if (url.origin !== base.origin || !withinBase) {
    throw new ApiProxyPathError('Proxied path escapes the upstream base')
  }
  return url.href
}

/** Bodies above this size are streamed to the upstream instead of buffered. */
export const STREAM_BODY_THRESHOLD_BYTES = 1024 * 1024

/**
 * Whether to stream the request body upstream rather than buffer it in memory.
 *
 * Uploads (multipart, large or chunked bodies) are streamed. Small bodies such as
 * JSON stay buffered, as with the old routeRules proxy: fetch can only replay a
 * buffered body when it follows a 307/308 (e.g. Gin's trailing-slash redirect);
 * with a streamed body that redirect fails.
 */
export function shouldStreamRequestBody(headers: {
  contentType?: string | null
  contentLength?: string | null
  transferEncoding?: string | null
}): boolean {
  if (headers.contentType && /^\s*multipart\//i.test(headers.contentType)) return true
  if (headers.transferEncoding && /chunked/i.test(headers.transferEncoding)) return true
  const length = Number(headers.contentLength)
  return Number.isFinite(length) && length > STREAM_BODY_THRESHOLD_BYTES
}

/** Resolve the upstream URL for a request path, or null if the path is not proxied. */
export function resolveUpstreamUrl(requestPath: string | undefined, env: Env, defaults: Partial<ApiProxyDefaults>): string | null {
  const match = matchProxyRoute(requestPath)
  if (!match) return null
  return buildUpstreamUrl(resolveProxyBase(match.route, env, defaults), match)
}
