-- The time zone each phone's IP is in, which its notifications write times in,
-- and the browsers that get them through web push (internal/webpush.go).
-- Times stay TIMESTAMPTZ, kept as UTC; the session's TimeZone is UTC too
-- (database.InitDB), whatever DATABASE_URL asks for.
-- (Also done by database.InitDB's AutoMigrate from models.PushToken and
-- models.WebPushSubscription.)
ALTER TABLE push_tokens ADD COLUMN IF NOT EXISTS time_zone VARCHAR(64) NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS web_push_subscriptions (
    endpoint   VARCHAR(1024) PRIMARY KEY,
    p256dh     VARCHAR(255) NOT NULL,
    auth       VARCHAR(255) NOT NULL,
    username   VARCHAR(255) NOT NULL,
    language   VARCHAR(5) NOT NULL DEFAULT 'vi',
    time_zone  VARCHAR(64) NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_web_push_subscriptions_username ON web_push_subscriptions (username);
