package database

import "testing"

func TestInUTC(t *testing.T) {
	cases := map[string]string{
		"host=x dbname=y TimeZone=Asia/Ho_Chi_Minh": "host=x dbname=y TimeZone=UTC",
		"host=x timezone=Asia/Ho_Chi_Minh dbname=y": "host=x TimeZone=UTC dbname=y",
		"host=x dbname=y":                                       "host=x dbname=y TimeZone=UTC",
		"postgres://u@h/db?sslmode=disable":                     "postgres://u@h/db?sslmode=disable&TimeZone=UTC",
		"postgres://u@h/db":                                     "postgres://u@h/db?TimeZone=UTC",
		"postgres://u@h/db?TimeZone=Asia/Tokyo&sslmode=disable": "postgres://u@h/db?TimeZone=UTC&sslmode=disable",
	}
	for dsn, want := range cases {
		if got := inUTC(dsn); got != want {
			t.Errorf("%s: got %s", dsn, got)
		}
	}
}
