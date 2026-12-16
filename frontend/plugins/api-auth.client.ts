import {
  getAnalyticsServiceBaseUrl,
  getAuditServiceBaseUrl,
  getAuthServiceBaseUrl,
  getMasterServiceBaseUrl,
  getPythonAiBaseUrl,
  getRiskServiceBaseUrl,
} from '~/composables/useApiUrl'

/**
 * Attaches the logged-in user's token to every $fetch call made to the
 * AuditSphere APIs, so stores don't each have to pass the Authorization header
 * (most of them didn't, which only worked while the backend skipped auth).
 *
 * Only requests to our own API base URLs get the token; calls to any other
 * origin are left alone so the token never leaks to third parties.
 *
 * Client-only on purpose: the app runs with ssr: false, and replacing the
 * global $fetch on the server would share one user's token across requests.
 */
export default defineNuxtPlugin(() => {
  const nuxtApp = useNuxtApp()
  const authStore = useAuthStore()
  let redirectingToLogin = false

  const apiBases = () => [
    getAuditServiceBaseUrl(),
    getMasterServiceBaseUrl(),
    getRiskServiceBaseUrl(),
    getAuthServiceBaseUrl(),
    getAnalyticsServiceBaseUrl(),
    getPythonAiBaseUrl(),
  ].filter(Boolean)

  const requestUrl = (request: RequestInfo | URL) =>
    typeof request === 'string' ? request : request instanceof URL ? request.href : request.url

  // Uploaded files (/uploads/*) are behind the same token check; relative in production,
  // on the API origin locally
  const uploadBases = () => [
    '/uploads/',
    `${getAuditServiceBaseUrl().replace(/\/api\/v1\/?$/, '')}/uploads/`,
  ]

  const isApiRequest = (url: string) =>
    apiBases().some(base => url.startsWith(base)) || uploadBases().some(base => url.startsWith(base))

  // Analytics / python-ai validate the token separately (and their callers already
  // swallow failures), so a 401 there must not log the whole app out
  const isSessionApiRequest = (url: string) => [
    getAuditServiceBaseUrl(),
    getMasterServiceBaseUrl(),
    getRiskServiceBaseUrl(),
    getAuthServiceBaseUrl(),
    ...uploadBases(),
  ].some(base => url.startsWith(base))

  // Auth endpoints return 401 for a wrong password; that must not end the session
  const isAuthEndpoint = (url: string) => /\/auth\/(login|verify-mfa-login|change-password|register)\b/.test(url)

  const isOnPublicAuthPage = () => {
    if (typeof window === 'undefined') return false
    return /^\/auth\/(login|mfa-login|forgot-password|reset-password)\b/.test(window.location.pathname)
  }

  const isDemoMode = () => {
    if (typeof window === 'undefined') return false
    return new URLSearchParams(window.location.search).get('demo') === 'true'
  }

  globalThis.$fetch = $fetch.create({
    onRequest({ request, options }) {
      if (!authStore.token || !isApiRequest(requestUrl(request))) return

      const headers = new Headers(options.headers as HeadersInit | undefined)
      if (!headers.has('Authorization')) {
        headers.set('Authorization', `Bearer ${authStore.token}`)
        options.headers = headers
      }
    },
    async onResponseError({ request, response }) {
      const url = requestUrl(request)
      // Expired or missing session: send the user back to login instead of
      // leaving pages falling back to unauthenticated errors.
      if (
        response.status === 401
        && isSessionApiRequest(url)
        && !isAuthEndpoint(url)
        && !isOnPublicAuthPage()
        && !isDemoMode()
        && !redirectingToLogin
      ) {
        redirectingToLogin = true
        try {
          await nuxtApp.runWithContext(() => {
            authStore._clearState()
            return navigateTo('/auth/login')
          })
        } finally {
          redirectingToLogin = false
        }
      }
    },
  }) as typeof $fetch
})
