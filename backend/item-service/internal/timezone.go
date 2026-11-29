package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// Each phone's and browser's time zone comes from the IP it connects from: its
// notifications write times in it, and the web app shows and picks times in it
// (GET /api/timezone). The times themselves are stored and sent as UTC.
//
// A geolocation service places the IP: each of TIMEZONE_LOOKUP_URLS in turn,
// "{ip}" standing for it, until one answers with the zone's name, either as
// plain text or as JSON's "timezone" (or "timezone.id"). The answer is kept
// for a day. An IP none can place (this machine, a home network, every
// service down) gets Vietnam time, where the couples live.

var defaultZoneLookups = []string{
	"https://ipinfo.io/{ip}/timezone",
	"https://get.geojs.io/v1/ip/geo/{ip}.json",
}

const (
	zoneKeptFor       = 24 * time.Hour
	zoneRetryAfter    = 10 * time.Minute // after no service could place the IP
	zoneLookupTimeout = 4 * time.Second
	zoneCacheMax      = 10000
)

type cachedZone struct {
	name  string
	until time.Time
}

var (
	zoneMu    sync.Mutex
	zoneCache = map[string]cachedZone{}

	locationsMu sync.Mutex
	locations   = map[string]*time.Location{}
)

// ClientIP is the address the request came from: nginx's X-Real-IP, which it
// sets itself, ahead of X-Forwarded-For, which the client could have written
func ClientIP(c *gin.Context) string {
	if addr, err := netip.ParseAddr(strings.TrimSpace(c.GetHeader("X-Real-IP"))); err == nil {
		return addr.String()
	}
	return c.ClientIP()
}

// TimeZoneOf names the zone the request's IP is in, e.g. "Asia/Ho_Chi_Minh"
func TimeZoneOf(c *gin.Context) string {
	return TimeZoneForIP(c.Request.Context(), ClientIP(c))
}

func TimeZoneForIP(ctx context.Context, ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return jobTimeZone
	}
	addr = addr.Unmap()
	key := addr.String()

	now := time.Now()
	zoneMu.Lock()
	cached, ok := zoneCache[key]
	zoneMu.Unlock()
	if ok && now.Before(cached.until) {
		return cached.name
	}

	// Not cut short when the caller hangs up: the answer is kept for next time
	name, found := lookUpZone(context.WithoutCancel(ctx), key)
	until := now.Add(zoneKeptFor)
	if !found {
		name, until = jobTimeZone, now.Add(zoneRetryAfter)
	}

	zoneMu.Lock()
	if len(zoneCache) >= zoneCacheMax {
		for k, v := range zoneCache {
			if !now.Before(v.until) {
				delete(zoneCache, k)
			}
		}
		if len(zoneCache) >= zoneCacheMax {
			zoneCache = map[string]cachedZone{}
		}
	}
	zoneCache[key] = cachedZone{name, until}
	zoneMu.Unlock()
	return name
}

func lookUpZone(ctx context.Context, ip string) (string, bool) {
	for _, pattern := range zoneLookups() {
		url := strings.ReplaceAll(pattern, "{ip}", ip)
		name, err := askZone(ctx, url)
		if err == nil && validZone(name) {
			return name, true
		}
		log.Printf("[timezone] %s did not place an IP (%q, %v)", hostOf(pattern), name, err)
	}
	return "", false
}

func askZone(ctx context.Context, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, zoneLookupTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json, text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("answered %d", resp.StatusCode)
	}
	return zoneInAnswer(body), nil
}

// zoneInAnswer reads the zone's name out of a lookup's answer: plain text, or
// JSON with "timezone" as the name or as an object with it in "id"
func zoneInAnswer(body []byte) string {
	if !json.Valid(body) {
		return strings.TrimSpace(string(body))
	}
	var answer struct {
		TimeZone json.RawMessage `json:"timezone"`
	}
	if json.Unmarshal(body, &answer) != nil || len(answer.TimeZone) == 0 {
		return ""
	}
	var name string
	if json.Unmarshal(answer.TimeZone, &name) == nil {
		return name
	}
	var zone struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(answer.TimeZone, &zone)
	return zone.ID
}

func validZone(name string) bool {
	if name == "" || name == "Local" || len(name) > 64 {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

// LocationOf is the named zone, or Vietnam time for a name that isn't one
func LocationOf(name string) *time.Location {
	if !validZone(name) {
		return jobLocation()
	}
	locationsMu.Lock()
	defer locationsMu.Unlock()
	if loc, ok := locations[name]; ok {
		return loc
	}
	loc, _ := time.LoadLocation(name)
	locations[name] = loc
	return loc
}

func zoneLookups() []string {
	raw := strings.TrimSpace(os.Getenv("TIMEZONE_LOOKUP_URLS"))
	if raw == "" {
		return defaultZoneLookups
	}
	var urls []string
	for _, u := range strings.Split(raw, ",") {
		if u = strings.TrimSpace(u); u != "" {
			urls = append(urls, u)
		}
	}
	return urls
}

// For the log: the service, without the IP or any token in the URL
func hostOf(pattern string) string {
	rest := pattern
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
	}
	if i := strings.IndexAny(rest, "/?"); i >= 0 {
		rest = rest[:i]
	}
	return rest
}
