package middleware

import (
	"crypto/md5"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// CacheConfig defines cache parameters for a route
type CacheConfig struct {
	MaxAge   int    // Time-to-live in seconds
	// IsPublic controls the Cache-Control visibility token. Keep this false for
	// anything behind authentication: "public" lets Kong proxy-cache, a CDN or
	// any shared proxy store the response and replay it to a caller who never
	// presented a token. Every route below is authenticated, so all are private.
	IsPublic bool
	VaryBy   string // Vary header value (e.g., "Accept-Encoding")
	NoCache  bool   // Sends "private, no-cache" so mutations show immediately on next load
}

// DefaultCacheConfigs maps routes to their cache configurations
var DefaultCacheConfigs = map[string]CacheConfig{
	// Audit Result Reports - dashboard data
	"GET /api/v1/audit-result-reports/recent-findings": {
		MaxAge:   60,  // 1 minute - updated frequently
		IsPublic: false,
		VaryBy:   "Accept-Encoding, Authorization",
	},
	// Only approved AOIs are listed, so an approval must show at once
	"GET /api/v1/audit-result-reports/auto-findings": {
		NoCache: true,
		VaryBy:  "Accept-Encoding, Authorization",
	},
	// Annual Audit Plans - edited on the same screen, must always revalidate
	"GET /api/v1/annual-audit-plans": {
		NoCache: true,
		VaryBy:  "Accept-Encoding, Authorization",
	},
	// Assignments
	"GET /api/v1/audit-assignments": {
		MaxAge:   300, // 5 minutes
		IsPublic: false,
		VaryBy:   "Accept-Encoding, Authorization",
	},
	// Activities
	"GET /api/v1/audit-activities": {
		MaxAge:   300, // 5 minutes
		IsPublic: false,
		VaryBy:   "Accept-Encoding, Authorization",
	},
	// Strategic Plans - edited on the same screen, must always revalidate
	"GET /api/v1/strategic-plans": {
		NoCache: true,
		VaryBy:  "Accept-Encoding, Authorization",
	},
	// Audit Charters
	"GET /api/v1/audit-charters": {
		MaxAge:   1800, // 30 minutes - stable data
		IsPublic: false,
		VaryBy:   "Accept-Encoding, Authorization",
	},
	// Audit Mandates
	"GET /api/v1/audit-mandates": {
		MaxAge:   1800, // 30 minutes - stable data
		IsPublic: false,
		VaryBy:   "Accept-Encoding, Authorization",
	},
}

// responseWriter captures response data for cache header generation
type responseWriter struct {
	gin.ResponseWriter
	body []byte
}

func (w *responseWriter) Write(b []byte) (int, error) {
	w.body = append(w.body, b...)
	return w.ResponseWriter.Write(b)
}

// ResponseCache returns a middleware that sets cache headers on GET responses
func ResponseCache() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Only cache GET and HEAD requests
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			c.Next()
			return
		}

		// Get cache config for this route, if any
		routeKey := fmt.Sprintf("%s %s", c.Request.Method, c.Request.URL.Path)
		config, exists := DefaultCacheConfigs[routeKey]
		if !exists {
			// No cache config for this route
			c.Next()
			return
		}

		if config.NoCache {
			c.Header("Cache-Control", "private, no-cache")
			c.Header("Vary", config.VaryBy)
			c.Next()
			return
		}

		// Wrap response writer to capture body
		wrappedWriter := &responseWriter{ResponseWriter: c.Writer}
		c.Writer = wrappedWriter

		// Process request
		c.Next()

		// Only cache successful responses (2xx)
		if c.Writer.Status() < 200 || c.Writer.Status() >= 300 {
			return
		}

		// Generate ETag from response body
		hash := md5.New()
		io.WriteString(hash, fmt.Sprintf("%s-%d", string(wrappedWriter.body), time.Now().Unix()))
		etag := fmt.Sprintf(`"%x"`, hash.Sum(nil))

		// Set cache headers
		visibility := "public"
		if !config.IsPublic {
			visibility = "private"
		}

		c.Header("Cache-Control", fmt.Sprintf("%s, max-age=%d", visibility, config.MaxAge))
		c.Header("ETag", etag)
		c.Header("Vary", config.VaryBy)
		c.Header("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
		c.Header("Expires", time.Now().Add(time.Duration(config.MaxAge)*time.Second).UTC().Format(http.TimeFormat))
	}
}

// SetCacheControl is a helper to set cache headers for a specific response
// Callers behind authentication must pass isPublic=false; see CacheConfig.IsPublic.
func SetCacheControl(c *gin.Context, maxAge int, isPublic bool) {
	visibility := "public"
	if !isPublic {
		visibility = "private"
	}

	c.Header("Cache-Control", fmt.Sprintf("%s, max-age=%d", visibility, maxAge))
	c.Header("Vary", "Accept-Encoding, Authorization")
	c.Header("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
	c.Header("Expires", time.Now().Add(time.Duration(maxAge)*time.Second).UTC().Format(http.TimeFormat))
}

// SetETag generates and sets an ETag for the response
func SetETag(c *gin.Context, data string) {
	hash := md5.New()
	io.WriteString(hash, data)
	etag := fmt.Sprintf(`"%x"`, hash.Sum(nil))
	c.Header("ETag", etag)
}

// InvalidateCache should be called when data is written/deleted
// In a distributed system, this would publish to a queue to invalidate all caches
func InvalidateCache(patterns ...string) {
	// TODO: Implement Redis invalidation for distributed systems
	// For now, we rely on HTTP cache expiration and client-side cache busting
	//
	// In production with Redis:
	// - Pattern 1: "/audit-result-reports/*" -> invalidate all findings caches
	// - Pattern 2: "/audit-assignments/*" -> invalidate assignment caches
	// - Pattern 3: "/dashboard/*" -> invalidate all dashboard caches
	//
	// Cache invalidation can be done via:
	// 1. Redis DEL command with key patterns
	// 2. Publishing to a topic for other instances to invalidate
	// 3. Setting cache version numbers and incrementing on mutations
}
