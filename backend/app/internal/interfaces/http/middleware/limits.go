package middleware

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// MaxBody rejects request bodies larger than limit bytes.
func MaxBody(limit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.ContentLength > limit {
			abortJSON(c, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}

type window struct {
	start time.Time
	count int
}

// RateLimit allows at most max requests per client IP in each window. It is a
// small in-memory fixed-window limiter, enough to stop one client flooding the
// public report endpoint or hammering the login form.
func RateLimit(max int, per time.Duration) gin.HandlerFunc {
	var (
		mu      sync.Mutex
		clients = map[string]*window{}
		lastGC  = time.Now()
	)
	return func(c *gin.Context) {
		now := time.Now()
		ip := c.ClientIP()

		mu.Lock()
		if now.Sub(lastGC) > 2*per { // drop stale entries so the map cannot grow forever
			for k, w := range clients {
				if now.Sub(w.start) > per {
					delete(clients, k)
				}
			}
			lastGC = now
		}
		w, ok := clients[ip]
		if !ok || now.Sub(w.start) >= per {
			w = &window{start: now}
			clients[ip] = w
		}
		w.count++
		over := w.count > max
		retry := int(per.Seconds() - now.Sub(w.start).Seconds())
		mu.Unlock()

		if over {
			if retry < 1 {
				retry = 1
			}
			c.Header("Retry-After", strconv.Itoa(retry))
			abortJSON(c, http.StatusTooManyRequests, "too many requests, please slow down")
			return
		}
		c.Next()
	}
}
