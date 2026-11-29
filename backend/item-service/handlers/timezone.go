package handlers

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/viettungvuong/emiumuagi-backend/internal"
)

// GetTimeZone tells the web app which zone to show and pick times in: the one
// the caller's IP is in (internal/timezone.go). Times are sent and stored as UTC.
func GetTimeZone(c *gin.Context) {
	zone := internal.TimeZoneOf(c)
	log.Printf("[timezone] %s is on %s", c.GetString("username"), zone)
	c.Header("Cache-Control", "no-store") // a new network may be in another zone
	c.JSON(http.StatusOK, gin.H{"time_zone": zone})
}
