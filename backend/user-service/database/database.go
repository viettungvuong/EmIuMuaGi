package database

import (
	"context"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/viettungvuong/emiumuagi-user-service/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var DB *gorm.DB

func InitDB() {
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	dsn = inUTC(dsn)

	// 1. Connect to the default 'postgres' database to check/create the target database
	defaultDSN := regexp.MustCompile(`dbname=[^\s]+`).ReplaceAllString(dsn, "dbname=postgres")
	tempDB, err := gorm.Open(postgres.Open(defaultDSN), &gorm.Config{})
	if err != nil {
		log.Fatal("Failed to connect to postgres server:", err)
	}

	// Ensure the underlying sql.DB gets closed when done
	if sqlDB, err := tempDB.DB(); err == nil {
		defer sqlDB.Close()
	}

	dbName := "emiumuagi_user"

	// 2. Check if the database already exists
	var count int64
	tempDB.Raw("SELECT count(*) FROM pg_database WHERE datname = ?", dbName).Scan(&count)

	if count == 0 {
		// PostgreSQL does not support IF NOT EXISTS, so we create it explicitly here
		// Note: Database names cannot be parameterized with '?', so fmt.Sprintf is required for identifiers.
		err = tempDB.Exec(fmt.Sprintf("CREATE DATABASE %s;", dbName)).Error
		if err != nil {
			log.Fatalf("Failed to create database %s: %v", dbName, err)
		}
	}

	// 3. Re-connect to the actual target database
	targetDSN := regexp.MustCompile(`dbname=[^\s]+`).ReplaceAllString(dsn, "dbname="+dbName)
	DB, err = openInUTC(targetDSN)
	if err != nil {
		log.Fatalf("Failed to connect to database %s: %v", dbName, err)
	}

	// Older rows can hold half-finished links from before linking became
	// transactional. Clear them first, otherwise the unique index on partner_id
	// cannot be built.
	if DB.Migrator().HasTable(&models.User{}) && DB.Migrator().HasColumn(&models.User{}, "PartnerID") {
		if err := clearBrokenPartnerLinks(DB); err != nil {
			log.Fatal("Failed to clean up partner links:", err)
		}
	}

	err = DB.AutoMigrate(&models.User{}, &models.Token{}, &models.Identity{})
	if err != nil {
		log.Fatal("Failed to migrate database:", err)
	}

	// Usernames are case insensitive, so "Tung" and "tung" can't both exist. Not
	// fatal: older rows may already hold such a pair, which has to be fixed by hand.
	if err := DB.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_users_lower_id ON users (lower(id))").Error; err != nil {
		log.Println("Could not add the case-insensitive username index:", err)
	}

	warnZonelessTimes(DB)

	log.Println("User Service database connected and migrated successfully.")
}

// Every time is stored as UTC, as in the item service (its database/database.go):
// columns are TIMESTAMPTZ, the session keeps UTC whatever TimeZone DATABASE_URL
// gives, and times come back as UTC. The apps show them in the zone the
// person's IP is in.
var timeZoneParam = regexp.MustCompile(`(?i)\btimezone=[^\s&]+`)

func inUTC(dsn string) string {
	switch {
	case timeZoneParam.MatchString(dsn):
		return timeZoneParam.ReplaceAllString(dsn, "TimeZone=UTC")
	case !strings.Contains(dsn, "://"): // host=... dbname=...
		return dsn + " TimeZone=UTC"
	case strings.Contains(dsn, "?"): // postgres://...?sslmode=...
		return dsn + "&TimeZone=UTC"
	default:
		return dsn + "?TimeZone=UTC"
	}
}

func openInUTC(dsn string) (*gorm.DB, error) {
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	sqlDB := stdlib.OpenDB(*config, stdlib.OptionAfterConnect(func(_ context.Context, conn *pgx.Conn) error {
		conn.TypeMap().RegisterType(&pgtype.Type{
			Name:  "timestamptz",
			OID:   pgtype.TimestamptzOID,
			Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC},
		})
		return nil
	}))
	return gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
}

// warnZonelessTimes names any column keeping times without a zone, which
// can't be told apart from UTC: it should be TIMESTAMPTZ like the rest
func warnZonelessTimes(db *gorm.DB) {
	var columns []struct{ TableName, ColumnName string }
	err := db.Raw(`SELECT table_name, column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND data_type = 'timestamp without time zone'`).Scan(&columns).Error
	if err != nil {
		log.Printf("Could not check the time columns: %v", err)
	}
	for _, c := range columns {
		log.Printf("WARNING: %s.%s keeps times without a zone; make it TIMESTAMPTZ so it is stored as UTC", c.TableName, c.ColumnName)
	}
}

// clearBrokenPartnerLinks unsets every partner_id that is not half of a mutual
// pair, self-links included, so at most one user points at any given partner.
func clearBrokenPartnerLinks(db *gorm.DB) error {
	res := db.Exec(`
		UPDATE users AS u
		SET partner_id = NULL
		WHERE u.partner_id IS NOT NULL
		  AND (
		    u.partner_id = u.id
		    OR NOT EXISTS (
		      SELECT 1 FROM users AS p
		      WHERE p.id = u.partner_id AND p.partner_id = u.id
		    )
		  )
	`)
	if res.Error != nil {
		return res.Error
	}

	if res.RowsAffected > 0 {
		log.Printf("Cleared %d one-sided partner link(s)", res.RowsAffected)
	}

	return nil
}
