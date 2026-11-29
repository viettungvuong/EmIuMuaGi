package internal

import (
	"context"
	"testing"
)

func TestZoneInAnswer(t *testing.T) {
	cases := map[string]string{
		"Asia/Ho_Chi_Minh\n":                                               "Asia/Ho_Chi_Minh", // ipinfo.io
		`{"ip":"8.8.8.8","timezone":"America\/Chicago"}`:                   "America/Chicago",  // geojs, ip-api
		`{"success":true,"timezone":{"id":"Europe/Paris","utc":"+01:00"}}`: "Europe/Paris",     // ipwho.is
		`{"error":true,"reason":"RateLimited"}`:                            "",
	}
	for answer, want := range cases {
		if got := zoneInAnswer([]byte(answer)); got != want {
			t.Errorf("%s: got %q, want %q", answer, got, want)
		}
	}
}

func TestZoneForUnplaceableIPs(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::1", "192.168.1.10", "10.0.0.2", "not an ip", ""} {
		if got := TimeZoneForIP(context.Background(), ip); got != jobTimeZone {
			t.Errorf("%q got %q", ip, got)
		}
	}
}

func TestLocationOf(t *testing.T) {
	if LocationOf("Europe/Paris").String() != "Europe/Paris" {
		t.Error("Paris is not Paris")
	}
	for _, name := range []string{"", "Local", "Mars/Olympus"} {
		if LocationOf(name).String() != jobTimeZone {
			t.Errorf("%q did not fall back to Vietnam time", name)
		}
	}
}
