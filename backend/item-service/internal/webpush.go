package internal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/viettungvuong/emiumuagi-backend/models"
)

// Web push: the digest and nudges for browsers (frontend/src/webPush.js), which
// public/sw.js shows even with the page closed. Messages are signed with the
// VAPID key pair in VAPID_PUBLIC_KEY / VAPID_PRIVATE_KEY (`item-service
// -vapid-keys` makes one); without it browsers can't subscribe. New keys cut
// off every browser subscribed with the old ones, until the app is opened again.

const (
	webPushTimeout     = 15 * time.Second
	webPushConcurrency = 8
	defaultVAPIDSub    = "https://emiumuagi.online" // who push services can contact
)

// The push services browsers subscribe through, the only places a
// subscription's endpoint may point: Chrome, Edge (and other Chromium ones),
// Firefox, Windows, Safari
var webPushHosts = []string{
	"fcm.googleapis.com",
	"android.googleapis.com",
	".push.services.mozilla.com",
	".notify.windows.com",
	".push.apple.com",
}

// WebPushKey is the public key browsers subscribe with, "" until web push is set up
func WebPushKey() string {
	if strings.TrimSpace(os.Getenv("VAPID_PRIVATE_KEY")) == "" {
		return ""
	}
	return strings.TrimSpace(os.Getenv("VAPID_PUBLIC_KEY"))
}

// IsWebPushEndpoint tells an endpoint at a known push service from anything
// else, so the server never sends requests where a client points it
func IsWebPushEndpoint(endpoint string) bool {
	if len(endpoint) > 1024 {
		return false
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, allowed := range webPushHosts {
		if host == allowed || (strings.HasPrefix(allowed, ".") && strings.HasSuffix(host, allowed)) {
			return true
		}
	}
	return false
}

// ValidWebPushKeys tells whether a browser's p256dh and auth keys are what
// they should be: a P-256 public key and 16 random bytes, base64 (URL) encoded
func ValidWebPushKeys(p256dh, auth string) bool {
	decode := func(s string) []byte {
		s = strings.TrimRight(s, "=")
		if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
			return b
		}
		b, _ := base64.RawStdEncoding.DecodeString(s)
		return b
	}
	key, secret := decode(p256dh), decode(auth)
	return len(key) == 65 && key[0] == 4 && len(secret) == 16
}

// GenerateVAPIDKeys makes a new key pair for VAPID_PUBLIC_KEY / VAPID_PRIVATE_KEY
func GenerateVAPIDKeys() (public, private string, err error) {
	private, public, err = webpush.GenerateVAPIDKeys()
	return public, private, err
}

// What public/sw.js reads out of a message
type webPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Tag   string `json:"tag,omitempty"`
}

type webOutcome int

const (
	webSent   webOutcome = iota
	webGone              // unsubscribed, or subscribed with other keys: forget it
	webRetry             // the push service didn't take it this time
	webFailed            // refused for good (too big, malformed)
)

// sendWebPush hands one notification to the browser's push service
func sendWebPush(ctx context.Context, sub models.WebPushSubscription, n Notification) (webOutcome, error) {
	payload, err := json.Marshal(webPayload{Title: n.Title, Body: n.Body, Tag: n.Tag})
	if err != nil {
		return webFailed, err
	}

	ctx, cancel := context.WithTimeout(ctx, webPushTimeout)
	defer cancel()

	subject := strings.TrimSpace(os.Getenv("VAPID_SUBJECT"))
	if subject == "" {
		subject = defaultVAPIDSub
	}
	resp, err := webpush.SendNotificationWithContext(ctx, payload,
		&webpush.Subscription{Endpoint: sub.Endpoint, Keys: webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth}},
		&webpush.Options{
			Subscriber:      subject,
			VAPIDPublicKey:  WebPushKey(),
			VAPIDPrivateKey: strings.TrimSpace(os.Getenv("VAPID_PRIVATE_KEY")),
			TTL:             max(60, int(n.TTL.Seconds())),
			Urgency:         webpush.UrgencyHigh,
		})
	if err != nil {
		var netErr *url.Error // the push service didn't answer
		if ctx.Err() != nil || errors.As(err, &netErr) {
			return webRetry, err
		}
		return webFailed, err // keys that can't be used
	}
	defer resp.Body.Close()

	switch status := resp.StatusCode; {
	case status >= 200 && status < 300:
		return webSent, nil
	case status == http.StatusNotFound || status == http.StatusGone,
		status == http.StatusUnauthorized || status == http.StatusForbidden:
		return webGone, fmt.Errorf("%s answered %d", hostOf(sub.Endpoint), status)
	case status == http.StatusTooManyRequests || status >= 500:
		return webRetry, fmt.Errorf("%s answered %d", hostOf(sub.Endpoint), status)
	default:
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return webFailed, fmt.Errorf("%s answered %d: %s", hostOf(sub.Endpoint), status, strings.TrimSpace(string(detail)))
	}
}
