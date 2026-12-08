import yaml from "@rollup/plugin-yaml";
import { fileURLToPath } from "node:url";

// https://nuxt.com/docs/api/configuration/nuxt-config
const isProd = process.env.NODE_ENV === 'production';
const defaultBaseUrl = '/api/v1';
const defaultAnalyticsUrl = '/api/analytics';
const defaultPythonAiUrl = '/api/python-ai';
const defaultProxyTarget = isProd ? "http://kong:8080/api/v1/**" : "http://localhost:8080/api/v1/**";
const defaultAnalyticsProxyTarget = isProd ? "http://kong:8080/api/analytics/**" : "http://localhost:8080/api/analytics/**";
const defaultUploadsProxyTarget = isProd ? "http://kong:8080/uploads/**" : "http://localhost:8080/uploads/**";
const defaultPythonAiProxyTarget = isProd ? "http://python-ai:8000/**" : "http://localhost:8000/**";

const sanitizePublicUrl = (url: string | undefined, defaultVal: string) => {
  if (!url || (isProd && url.includes('localhost'))) {
    return defaultVal;
  }
  return url;
};

export default defineNuxtConfig({
  components: [
    { path: '~/components/shared', pathPrefix: false },
    '~/components',
  ],
  devtools: {
    enabled: false,
  },
  telemetry: false,
  modules: [
    "@pinia/nuxt",
    "@nuxt/ui",
    "@nuxt/eslint",
    "@vueuse/nuxt",
    "@nuxt/image",
    "nuxt-charts",
    "nuxt-chatgpt",
  ],
  // Fonts are self-hosted via @fontsource (imported in assets/css/main.css).
  // @nuxt/fonts is disabled so nothing is resolved from Google/CDN providers.
  ui: {
    fonts: false,
  },
  // Icons are served from the locally installed @iconify-json/* collections,
  // never from the public Iconify API (on-prem installs have no internet).
  icon: {
    provider: "server",
    fallbackToApi: false,
    // Keep the endpoint off /api/* so it never collides with the Kong-proxied API routes.
    localApiEndpoint: "/_nuxt_icon",
    serverBundle: {
      collections: ["lucide", "heroicons"],
    },
    clientBundle: {
      // Statically referenced icons are bundled into the client build.
      scan: true,
      sizeLimitKb: 512,
    },
  },
  ssr: false,
  routeRules: {
    "/**": {
      ssr: false,
      headers: {
        "X-Robots-Tag": "noindex, nofollow, noarchive, nosnippet"
      }
    },
    "/executive-summary-upload": { redirect: "/executive-summary/upload" },
    "/audit-result-report/executive-summary": { redirect: "/executive-summary" },
    "/audit-result-report/executive-summary-upload": { redirect: "/executive-summary/upload" },
    "/audit-result-report/executive-summary/upload": { redirect: "/executive-summary/upload" },
    "/audit-result-report/executive-summary-compilation": { redirect: "/executive-summary-compilation" },
    "/audit-result-report/executive-summary-compilation/upload": { redirect: "/executive-summary-compilation/upload" },
    "/executive-summary-compilation-upload": { redirect: "/executive-summary-compilation/upload" },
    // /api/v1, /api/analytics, /api/python-ai and /uploads are proxied by
    // server/middleware/api-proxy.ts, which reads its upstreams at runtime.
    // Do not add `proxy` route rules here: their targets are frozen at build time,
    // and the one .output shared by every tenant stack would then send all tenants
    // to the build machine's gateway.
  },
  alias: {
    "@": fileURLToPath(new URL("./", import.meta.url)),
    "@components": fileURLToPath(new URL("./components", import.meta.url)),
    "@composables": fileURLToPath(new URL("./composables", import.meta.url)),
    "@layouts": fileURLToPath(new URL("./layouts", import.meta.url)),
    "@pages": fileURLToPath(new URL("./pages", import.meta.url)),
    "@stores": fileURLToPath(new URL("./stores", import.meta.url)),
    "@utils": fileURLToPath(new URL("./utils", import.meta.url)),
    "@types": fileURLToPath(new URL("./types", import.meta.url)),
    "@assets": fileURLToPath(new URL("./assets", import.meta.url)),
  },
  typescript: {
    strict: true,
    typeCheck: false, // Disable during dev for better performance, use 'npm run type-check' instead
  },
  css: ["~/assets/css/main.css"],
  app: {
    head: {
      title: "Risk-Based Internal Audit System",
      meta: [
        { charset: "utf-8" },
        { name: "viewport", content: "width=device-width, initial-scale=1" },
        {
          name: "description",
          content: "Enterprise Risk Management and Internal Audit System",
        },
        { name: "robots", content: "noindex, nofollow, noarchive, nosnippet" },
        { name: "googlebot", content: "noindex, nofollow, noarchive, nosnippet" },
        { name: "bingbot", content: "noindex, nofollow, noarchive, nosnippet" },
      ],
      link: [
        { rel: "icon", type: "image/png", href: "/favicon.png" },
      ],
      script: [
        // CATATAN: Tailwind & Vue 3 CDN TIDAK boleh dimasukkan di sini
      ],
    },
  },
  eslint: {
    config: {
      stylistic: {
        commaDangle: "never",
        braceStyle: "1tbs",
      },
    },
  },
  runtimeConfig: {
    // Private keys (only available server-side)
    apiSecret: "",

    // Fallback upstreams for server/middleware/api-proxy.ts, fixed at build time.
    // At runtime API_BASE_URL_SERVER, ANALYTICS_API_BASE_URL_SERVER,
    // PYTHON_AI_BASE_URL_SERVER and UPLOADS_BASE_URL_SERVER take precedence, so a
    // tenant container reaches its own Kong with the same prebuilt .output.
    apiProxyDefaults: {
      api: process.env.API_BASE_URL_SERVER || defaultProxyTarget,
      analytics: process.env.ANALYTICS_API_BASE_URL_SERVER || defaultAnalyticsProxyTarget,
      pythonAi: process.env.PYTHON_AI_BASE_URL_SERVER || defaultPythonAiProxyTarget,
      uploads: process.env.UPLOADS_BASE_URL_SERVER || defaultUploadsProxyTarget,
    },

    // Public keys (exposed to client)
    public: {
      apiBase: sanitizePublicUrl(process.env.API_BASE_URL, defaultBaseUrl),
      analyticsApiBase: sanitizePublicUrl(process.env.ANALYTICS_API_BASE_URL, defaultAnalyticsUrl),
      pythonAiBaseUrl: sanitizePublicUrl(process.env.PYTHON_AI_BASE_URL, defaultPythonAiUrl),
      authServiceBaseUrl: sanitizePublicUrl(process.env.NUXT_PUBLIC_AUTH_SERVICE_BASE_URL, defaultBaseUrl),
      auditServiceBaseUrl: sanitizePublicUrl(process.env.NUXT_PUBLIC_AUDIT_SERVICE_BASE_URL, defaultBaseUrl),
      riskServiceBaseUrl: sanitizePublicUrl(process.env.NUXT_PUBLIC_RISK_SERVICE_BASE_URL, defaultBaseUrl),
      masterServiceBaseUrl: sanitizePublicUrl(process.env.NUXT_PUBLIC_MASTER_SERVICE_BASE_URL, defaultBaseUrl),
    },
  },

  compatibilityDate: "2026-01-23",
  future: {
    compatibilityVersion: 4,
  },
});