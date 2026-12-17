import {
  ApiProxyConfigError,
  ApiProxyPathError,
  buildUpstreamUrl,
  matchProxyRoute,
  resolveProxyBase,
  shouldStreamRequestBody,
  type ApiProxyDefaults
} from '../utils/apiProxy'

/**
 * Same-origin proxy for /api/v1, /api/analytics, /api/python-ai and /uploads.
 *
 * Replaces the `proxy` routeRules, whose targets were frozen into .output at build
 * time. The upstream is read from API_BASE_URL_SERVER, ANALYTICS_API_BASE_URL_SERVER,
 * PYTHON_AI_BASE_URL_SERVER and UPLOADS_BASE_URL_SERVER on every request, so each
 * tenant container reaches its own Kong. When unset, the build-time values in
 * runtimeConfig.apiProxyDefaults apply (see nuxt.config.ts and utils/apiProxy.ts).
 *
 * Forwarding is h3's proxyRequest, the same call routeRules.proxy made: all methods,
 * headers (minus hop-by-hop, host and accept), query strings, multiple Set-Cookie
 * headers and a streamed response body. The browser's Cookie header is removed
 * beforehand by server/plugins/strip-proxy-cookies.ts.
 */
export default defineEventHandler(async (event) => {
  const match = matchProxyRoute(event.path)
  if (!match) return

  let target: string
  try {
    const base = resolveProxyBase(
      match.route,
      process.env,
      useRuntimeConfig(event).apiProxyDefaults as Partial<ApiProxyDefaults>
    )
    target = buildUpstreamUrl(base, match)
  } catch (error) {
    if (error instanceof ApiProxyPathError) {
      throw createError({ statusCode: 400, statusMessage: 'Bad Request' })
    }
    if (error instanceof ApiProxyConfigError) {
      console.error(`[api-proxy] ${error.message}`)
      throw createError({ statusCode: 502, statusMessage: 'Bad Gateway' })
    }
    throw error
  }

  // Abort the upstream request when the browser goes away. Without this an SSE
  // stream (e.g. /api/v1/provisioning/jobs/{id}/events) keeps its upstream
  // connection open after the tab is closed.
  const res = event.node.res
  const controller = new AbortController()
  const onClose = () => {
    if (!res.writableFinished) controller.abort()
  }
  res.once('close', onClose)

  try {
    return await proxyRequest(event, target, {
      streamRequest: shouldStreamRequestBody({
        contentType: getRequestHeader(event, 'content-type'),
        contentLength: getRequestHeader(event, 'content-length'),
        transferEncoding: getRequestHeader(event, 'transfer-encoding')
      }),
      // Do not flush headers early (e.g. res.flushHeaders() for SSE in onResponse):
      // h3's sendProxy treats headersSent as "already handled" and would then
      // return without streaming the body. Chunks are written as they arrive.
      fetchOptions: { signal: controller.signal }
    })
  } catch (error) {
    if (controller.signal.aborted) {
      if (!res.writableEnded) res.end()
      return
    }
    throw error
  } finally {
    res.off('close', onClose)
  }
})
