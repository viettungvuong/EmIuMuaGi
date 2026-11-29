package internal

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/viettungvuong/emiumuagi-backend/database"
	"github.com/viettungvuong/emiumuagi-backend/models"
)

// Device is somewhere notifications go: a phone (its Expo push token) or a
// browser (its web push subscription), with the language and time zone its
// text is written in
type Device struct {
	Username string
	Language string
	TimeZone string

	phone   string                      // an Expo push token, or
	browser *models.WebPushSubscription // a browser
}

// Location is the zone the device's times are written in
func (d Device) Location() *time.Location { return LocationOf(d.TimeZone) }

// LoadDevices lists the phones and browsers of the given people, or everyone's
func LoadDevices(usernames ...string) ([]Device, error) {
	phones := database.DB.Model(&models.PushToken{})
	browsers := database.DB.Model(&models.WebPushSubscription{})
	if len(usernames) > 0 {
		phones = phones.Where("username IN ?", usernames)
		browsers = browsers.Where("username IN ?", usernames)
	}

	var tokens []models.PushToken
	if err := phones.Find(&tokens).Error; err != nil {
		return nil, fmt.Errorf("could not load phones: %w", err)
	}
	var subs []models.WebPushSubscription
	if err := browsers.Find(&subs).Error; err != nil {
		return nil, fmt.Errorf("could not load browsers: %w", err)
	}

	devices := make([]Device, 0, len(tokens)+len(subs))
	for _, t := range tokens {
		devices = append(devices, Device{Username: t.Username, Language: t.Language, TimeZone: t.TimeZone, phone: t.Token})
	}
	for i := range subs {
		s := &subs[i]
		devices = append(devices, Device{Username: s.Username, Language: s.Language, TimeZone: s.TimeZone, browser: s})
	}
	return devices, nil
}

// Notification is what one device is told
type Notification struct {
	To    Device
	Title string
	Body  string
	// How long a browser's push service may hold it while the browser is off,
	// before it's no use any more
	TTL time.Duration
	// A browser shows a notification with the same tag in place of the last one
	Tag string
}

// Deliver sends each notification, to phones through Expo and to browsers
// through their push services, and forgets the devices the app is gone from.
// It returns the people who got nothing on any of their devices for a reason
// worth trying again (a push service didn't answer), and what went wrong.
func Deliver(ctx context.Context, notes []Notification) (unreached map[string]bool, err error) {
	reached, failed := map[string]bool{}, map[string]bool{}
	var errs []error

	var toPhones, toBrowsers []Notification
	for _, n := range notes {
		if n.To.phone != "" {
			toPhones = append(toPhones, n)
		} else if n.To.browser != nil {
			toBrowsers = append(toBrowsers, n)
		}
	}

	if len(toPhones) > 0 {
		messages := make([]PushMessage, len(toPhones))
		for i, n := range toPhones {
			messages[i] = PushMessage{
				To: n.To.phone, Title: n.Title, Body: n.Body,
				Sound: "default", ChannelID: PushChannel, Priority: "high",
			}
		}
		retry, gone, err := SendPush(ctx, messages)
		if err != nil {
			errs = append(errs, err)
		}
		for i, n := range toPhones {
			if retry[i] {
				failed[n.To.Username] = true
			} else {
				reached[n.To.Username] = true
			}
		}
		forget(&models.PushToken{}, "token", dedupe(gone), "phone")
	}

	if len(toBrowsers) > 0 {
		outcomes := make([]webOutcome, len(toBrowsers))
		sendErrs := make([]error, len(toBrowsers))
		slots := make(chan struct{}, webPushConcurrency)
		var wg sync.WaitGroup
		for i, n := range toBrowsers {
			wg.Add(1)
			slots <- struct{}{}
			go func() {
				defer func() { <-slots; wg.Done() }()
				outcomes[i], sendErrs[i] = sendWebPush(ctx, *n.To.browser, n)
			}()
		}
		wg.Wait()

		var gone []string
		for i, n := range toBrowsers {
			switch outcomes[i] {
			case webSent:
				reached[n.To.Username] = true
			case webRetry:
				failed[n.To.Username] = true
			case webGone:
				gone = append(gone, n.To.browser.Endpoint)
			}
			if sendErrs[i] != nil && outcomes[i] != webGone {
				errs = append(errs, fmt.Errorf("browser of %s: %w", n.To.Username, sendErrs[i]))
			}
		}
		forget(&models.WebPushSubscription{}, "endpoint", dedupe(gone), "browser")
	}

	unreached = map[string]bool{}
	for username := range failed {
		if !reached[username] {
			unreached[username] = true
		}
	}
	return unreached, errors.Join(errs...)
}

// forget deletes the devices the app is gone from
func forget(model any, column string, keys []string, kind string) {
	if len(keys) == 0 {
		return
	}
	if err := database.DB.Where(column+" IN ?", keys).Delete(model).Error; err != nil {
		log.Printf("[notify] could not forget %d %s(s) the app is gone from: %v", len(keys), kind, err)
		return
	}
	log.Printf("[notify] forgot %d %s(s) the app is gone from", len(keys), kind)
}

func dedupe(keys []string) []string {
	seen := map[string]bool{}
	out := keys[:0]
	for _, k := range keys {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}
