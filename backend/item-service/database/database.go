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
	"github.com/viettungvuong/emiumuagi-backend/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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

	dbName := "emiumuagi_item"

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

	// Items from before wanted_by existed were all hers, so they take 0 (girl)
	if err := DB.Exec(`ALTER TABLE IF EXISTS items
		ADD COLUMN IF NOT EXISTS wanted_by SMALLINT NOT NULL DEFAULT 0 CHECK (wanted_by IN (0, 1))`).Error; err != nil {
		log.Fatal("Failed to add items.wanted_by:", err)
	}

	if err := addNotifyStage(DB); err != nil {
		log.Fatal("Failed to add items.notify_stage:", err)
	}

	err = DB.AutoMigrate(
		&models.Item{},
		&models.Clothes{},
		&models.FoodAndDrink{},
		&models.Others{},
		&models.Restaurant{},
		&models.History{},
		&models.Review{},
		&models.Schedule{},
		&models.PushToken{},
		&models.WebPushSubscription{},
	)
	if err != nil {
		log.Fatal("Failed to migrate database:", err)
	}

	if err := linkNotifyStages(DB); err != nil {
		log.Fatal("Failed to set up notify_stages:", err)
	}
	warnZonelessTimes(DB)
	// -----------------------

	log.Println("Database connected and migrated successfully.")
}

// openInUTC connects so that times come back as UTC too, as they are stored,
// whatever zone this machine is in: the API sends them with a "Z"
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

// inUTC has the database session keep UTC, whatever TimeZone DATABASE_URL
// gives: times are stored as UTC (TIMESTAMPTZ) and shown in each person's own
// zone by the apps, so nothing on the server should depend on Vietnam time but
// the daily jobs, which say so themselves (internal/clock.go)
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

// addNotifyStage adds items.notify_stage to a list that already has items, as if
// the notification digest had always run: each item is put past the news it
// would have had by now, so the first digest doesn't bring up everything ever
// added, only the reminders still ahead of recent items. (migrations/003)
func addNotifyStage(db *gorm.DB) error {
	if !db.Migrator().HasTable(&models.Item{}) || db.Migrator().HasColumn(&models.Item{}, "NotifyStage") {
		return nil
	}

	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`ALTER TABLE items ADD COLUMN notify_stage SMALLINT NOT NULL DEFAULT 0`).Error; err != nil {
			return err
		}
		// Each existing item gets the stage it would have reached by now:
		//   added in the last 3 days → 1 (announced; 3-day and 1-week reminders still to come)
		//   3 to 7 days old          → 2 (3-day reminder counted as sent; 1-week one to come)
		//   older                    → 3 (done; no reminders)
		// The stages are passed as plain ints and cast to SMALLINT, so the CASE is
		// typed as the column's integer whatever type the driver sends them as
		return tx.Exec(`UPDATE items SET notify_stage = CASE
				WHEN created_at > ? THEN CAST(? AS SMALLINT)
				WHEN created_at > ? THEN CAST(? AS SMALLINT)
				ELSE CAST(? AS SMALLINT) END`,
			now.AddDate(0, 0, -3), int(models.NotifyAnnounced),
			now.AddDate(0, 0, -7), int(models.NotifyRemindedDays),
			int(models.NotifyDone),
		).Error
	})
}

// linkNotifyStages fills the notify_stages lookup table from models.NotifyStages
// (names updated if they change) and ties items.notify_stage to it with a
// foreign key, so a stage that isn't in the table can't be stored.
// (migrations/005)
func linkNotifyStages(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&models.NotifyStage{}); err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"name", "description"}),
		}).Create(&models.NotifyStages).Error; err != nil {
			return err
		}
		return tx.Exec(`DO $$
			BEGIN
				IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_items_notify_stage') THEN
					ALTER TABLE items ADD CONSTRAINT fk_items_notify_stage
						FOREIGN KEY (notify_stage) REFERENCES notify_stages (id);
				END IF;
			END $$`).Error
	})
}
