package handlers

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/viettungvuong/emiumuagi-backend/database"
	"github.com/viettungvuong/emiumuagi-backend/internal"
	"github.com/viettungvuong/emiumuagi-backend/models"
	"gorm.io/gorm/clause"
)

// SavePushToken signs this phone up for the notification digest
// (internal/notify.go), in the language the app is in and with times in the
// zone its IP is in. The app sends it on every launch and language change; a
// phone signed in as someone else before moves to the caller.
func SavePushToken(c *gin.Context) {
	username := c.GetString("username")

	var input struct {
		Token    string `json:"token" binding:"required"`
		Language string `json:"language"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || !internal.IsExpoPushToken(input.Token) {
		log.Printf("[notify] save token for %s: invalid request (%v)", username, err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid push token"})
		return
	}

	token := models.PushToken{
		Token:    input.Token,
		Username: username,
		Language: internal.DigestLanguage(input.Language),
		TimeZone: internal.TimeZoneOf(c),
	}
	err := database.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "token"}},
		DoUpdates: clause.AssignmentColumns([]string{"username", "language", "time_zone", "updated_at"}),
	}).Create(&token).Error
	if err != nil {
		log.Printf("[notify] save token for %s: %v", username, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save the push token"})
		return
	}

	log.Printf("[notify] %s gets notifications on a phone (%s, %s)", username, token.Language, token.TimeZone)
	c.Status(http.StatusNoContent)
}

// DeletePushToken stops the digest reaching this phone, as the caller logs out
func DeletePushToken(c *gin.Context) {
	username := c.GetString("username")

	var input struct {
		Token string `json:"token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		log.Printf("[notify] delete token for %s: invalid request (%v)", username, err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid push token"})
		return
	}

	res := database.DB.Where("token = ? AND username = ?", input.Token, username).Delete(&models.PushToken{})
	if res.Error != nil {
		log.Printf("[notify] delete token for %s: %v", username, res.Error)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete the push token"})
		return
	}

	log.Printf("[notify] %s stopped notifications on %d phone(s)", username, res.RowsAffected)
	c.Status(http.StatusNoContent)
}

// GetWebPushKey hands the browser the key it subscribes to web push with
func GetWebPushKey(c *gin.Context) {
	key := internal.WebPushKey()
	if key == "" {
		log.Printf("[notify] a browser asked to subscribe, but VAPID_PUBLIC_KEY / VAPID_PRIVATE_KEY are not set")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Browser notifications are not set up"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"public_key": key})
}

// SaveWebPush signs this browser up for the digest and nudges, as
// SavePushToken does a phone. The web app sends it on every load and language
// change while notifications are on; a browser signed in as someone else
// before moves to the caller.
func SaveWebPush(c *gin.Context) {
	username := c.GetString("username")

	// The browser's PushSubscription.toJSON()
	var input struct {
		Subscription struct {
			Endpoint string `json:"endpoint" binding:"required"`
			Keys     struct {
				P256dh string `json:"p256dh" binding:"required"`
				Auth   string `json:"auth" binding:"required"`
			} `json:"keys" binding:"required"`
		} `json:"subscription" binding:"required"`
		Language string `json:"language"`
	}
	err := c.ShouldBindJSON(&input)
	if err == nil && !internal.IsWebPushEndpoint(input.Subscription.Endpoint) {
		err = errors.New("endpoint is not at a known push service")
	}
	if err == nil && !internal.ValidWebPushKeys(input.Subscription.Keys.P256dh, input.Subscription.Keys.Auth) {
		err = errors.New("keys are not a P-256 key and a 16-byte secret")
	}
	if err != nil {
		log.Printf("[notify] save browser for %s: invalid request (%v)", username, err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid push subscription"})
		return
	}

	sub := models.WebPushSubscription{
		Endpoint: input.Subscription.Endpoint,
		P256dh:   input.Subscription.Keys.P256dh,
		Auth:     input.Subscription.Keys.Auth,
		Username: username,
		Language: internal.DigestLanguage(input.Language),
		TimeZone: internal.TimeZoneOf(c),
	}
	err = database.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "endpoint"}},
		DoUpdates: clause.AssignmentColumns([]string{"p256dh", "auth", "username", "language", "time_zone", "updated_at"}),
	}).Create(&sub).Error
	if err != nil {
		log.Printf("[notify] save browser for %s: %v", username, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to turn on browser notifications"})
		return
	}

	log.Printf("[notify] %s gets notifications in a browser (%s, %s)", username, sub.Language, sub.TimeZone)
	c.Status(http.StatusNoContent)
}

// DeleteWebPush stops the digest and nudges reaching this browser, as the
// caller turns them off or logs out
func DeleteWebPush(c *gin.Context) {
	username := c.GetString("username")

	var input struct {
		Endpoint string `json:"endpoint" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		log.Printf("[notify] delete browser for %s: invalid request (%v)", username, err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid push subscription"})
		return
	}

	res := database.DB.Where("endpoint = ? AND username = ?", input.Endpoint, username).Delete(&models.WebPushSubscription{})
	if res.Error != nil {
		log.Printf("[notify] delete browser for %s: %v", username, res.Error)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to turn off browser notifications"})
		return
	}

	log.Printf("[notify] %s stopped notifications in %d browser(s)", username, res.RowsAffected)
	c.Status(http.StatusNoContent)
}
