package internal

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/viettungvuong/emiumuagi-backend/models"
)

func TestIsWebPushEndpoint(t *testing.T) {
	ok := []string{
		"https://fcm.googleapis.com/fcm/send/abc:def",
		"https://updates.push.services.mozilla.com/wpush/v2/gAAAA",
		"https://wns2-par02p.notify.windows.com/w/?token=BQYAAA",
		"https://web.push.apple.com/QGuQyavXutnMH",
	}
	bad := []string{
		"http://fcm.googleapis.com/fcm/send/abc",
		"https://fcm.googleapis.com:8443/fcm/send/abc",
		"https://localhost/push",
		"https://127.0.0.1/push",
		"https://evil.com/fcm.googleapis.com",
		"https://fcm.googleapis.com.evil.com/x",
		"https://user@fcm.googleapis.com/x",
		"https://notify.windows.com.evil.com/x",
	}
	for _, e := range ok {
		if !IsWebPushEndpoint(e) {
			t.Errorf("refused %s", e)
		}
	}
	for _, e := range bad {
		if IsWebPushEndpoint(e) {
			t.Errorf("took %s", e)
		}
	}
}

func TestValidWebPushKeys(t *testing.T) {
	// From a real Chrome subscription
	p256dh := "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8QcYP7DkM"
	auth := "tBHItJI5svbpez7KI4CCXg"
	if !ValidWebPushKeys(p256dh, auth) {
		t.Error("refused real keys")
	}
	if ValidWebPushKeys("abc", auth) || ValidWebPushKeys(p256dh, "abc") {
		t.Error("took bad keys")
	}
}

func TestVAPIDKeysWork(t *testing.T) {
	public, private, err := GenerateVAPIDKeys()
	if err != nil || len(public) < 80 || len(private) < 40 {
		t.Fatalf("got %q / %q (%v)", public, private, err)
	}
}

func TestSendWebPushOutcomes(t *testing.T) {
	public, private, err := GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VAPID_PUBLIC_KEY", public)
	t.Setenv("VAPID_PRIVATE_KEY", private)

	// A browser's keys
	key, _ := ecdh.P256().GenerateKey(rand.Reader)
	secret := make([]byte, 16)
	rand.Read(secret)
	sub := models.WebPushSubscription{
		P256dh: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		Auth:   base64.RawURLEncoding.EncodeToString(secret),
	}
	if !ValidWebPushKeys(sub.P256dh, sub.Auth) {
		t.Fatal("made keys that don't pass")
	}

	cases := map[int]webOutcome{201: webSent, 410: webGone, 404: webGone, 403: webGone, 429: webRetry, 503: webRetry, 413: webFailed}
	for status, want := range cases {
		var got http.Header
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.Header
			w.WriteHeader(status)
		}))
		sub.Endpoint = srv.URL + "/push/abc"
		outcome, _ := sendWebPush(context.Background(), sub, Notification{Title: "t", Body: "b", TTL: 90 * time.Minute})
		srv.Close()
		if outcome != want {
			t.Errorf("%d: got outcome %d, want %d", status, outcome, want)
		}
		if got.Get("TTL") != "5400" || got.Get("Content-Encoding") != "aes128gcm" || !strings.HasPrefix(got.Get("Authorization"), "vapid t=") {
			t.Errorf("%d: headers %v", status, got)
		}
	}

	// Nobody there: worth trying again
	sub.Endpoint = "http://127.0.0.1:1/push"
	if outcome, _ := sendWebPush(context.Background(), sub, Notification{}); outcome != webRetry {
		t.Errorf("unreachable: got %d", outcome)
	}
}
