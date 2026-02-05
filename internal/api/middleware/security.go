package middleware

import (
	"github.com/gin-gonic/gin"
)

// SecurityHeadersMiddleware adds security-related headers to responses
func SecurityHeadersMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Strict Transport Security (HSTS)
		// Max-age: 1 year, include subdomains, preload
		c.Header("Strict-Transport-Security", "max-age=31536000; includeSubDomains; preload")

		// Content Security Policy (CSP)
		// Restrict sources to self by default
		c.Header("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none';")

		// X-Frame-Options
		// Prevent clickjacking
		c.Header("X-Frame-Options", "DENY")

		// X-Content-Type-Options
		// Prevent MIME sniffing
		c.Header("X-Content-Type-Options", "nosniff")

		// Referrer Policy
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")

		// Permissions Policy (formerly Feature Policy)
		c.Header("Permissions-Policy", "geolocation=(), microphone=(), camera=()")

		c.Next()
	}
}
