package handlers

import (
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// respondError sends the standard error envelope: {"success": false, "error": msg}.
func respondError(c *gin.Context, status int, msg string) {
	c.JSON(status, gin.H{"success": false, "error": msg})
}

// respondInternal logs the real error server-side and returns a generic 500 so
// database or driver details never reach the client.
func respondInternal(c *gin.Context, what string, err error) {
	log.Printf("[http] %s %s: %s: %v", c.Request.Method, c.Request.URL.Path, what, err)
	respondError(c, http.StatusInternalServerError, "internal server error")
}

// respondUnavailable is the 503 used when a dependency (usually the database) is down.
func respondUnavailable(c *gin.Context, what string, err error) {
	log.Printf("[http] %s %s: %s: %v", c.Request.Method, c.Request.URL.Path, what, err)
	respondError(c, http.StatusServiceUnavailable, what)
}

// formatTime renders a timestamp as RFC 3339 in UTC, e.g. 2026-11-18T09:30:00Z.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}
