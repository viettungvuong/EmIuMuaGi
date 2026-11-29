package main

// @title EmIuMuaGi Item Service API
// @version 1.0
// @description Microservice for item and history management.
// @host localhost:8002
// @BasePath /api

// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"github.com/viettungvuong/emiumuagi-backend/database"
	_ "github.com/viettungvuong/emiumuagi-backend/docs"
	"github.com/viettungvuong/emiumuagi-backend/handlers"
	"github.com/viettungvuong/emiumuagi-backend/internal"
)

func loadEnv() {
	_ = godotenv.Load(".env")

	executable, err := os.Executable()
	if err != nil {
		log.Printf("Could not locate executable while loading .env: %v", err)
		return
	}

	executableEnv := filepath.Join(filepath.Dir(executable), ".env")
	if err := godotenv.Load(executableEnv); err != nil && os.Getenv("DATABASE_URL") == "" {
		log.Printf("Could not load .env from %s: %v", executableEnv, err)
	}
}

func main() {
	loadEnv()

	port := flag.Int("port", internal.PreferredPort(8002), "port to try first; the next free one is used if it's taken")
	vapidKeys := flag.Bool("vapid-keys", false, "print a new key pair for browser notifications (VAPID_PUBLIC_KEY / VAPID_PRIVATE_KEY in .env) and exit")
	flag.Parse()

	if *vapidKeys {
		public, private, err := internal.GenerateVAPIDKeys()
		if err != nil {
			log.Fatalf("Could not make VAPID keys: %v", err)
		}
		fmt.Printf("VAPID_PUBLIC_KEY=%s\nVAPID_PRIVATE_KEY=%s\n", public, private)
		return
	}
	if internal.WebPushKey() == "" {
		log.Printf("[notify] VAPID_PUBLIC_KEY / VAPID_PRIVATE_KEY are not set: no browser notifications (make a pair with -vapid-keys)")
	}

	database.InitDB()

	// Clears out items that have sat soft deleted past the retention window
	internal.StartPurgeJob()

	// The notification digest at 0:00, 9:00 and 17:00 on phones and browsers:
	// dates, new items, reminders
	internal.StartNotifyJob()
	// Nudges at items' own times: before a deadline, before and at the time to buy
	internal.StartNudgeJob()

	r := gin.Default()

	// Root path
	r.GET("/", func(c *gin.Context) {
		c.JSON(200, gin.H{"message": "EmIuMuaGi API is running"})
	})

	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	api := r.Group("/api")
	api.Use(internal.AuthMiddleware())
	{
		items := api.Group("/items")
		{
			items.GET("", handlers.GetItems)
			items.POST("", handlers.CreateItem)
			items.DELETE("/:item_id", handlers.DeleteItem)
			items.PATCH("/:item_id/bought", handlers.MarkItemAsBought)
			items.POST("/:item_id/files", handlers.UploadItemFiles)
			items.GET("/:item_id/tasks/:task_id", handlers.TaskStatus)
		}

		history := api.Group("/history")
		{
			history.GET("", handlers.GetHistories)
			history.POST("/:history_id/review", handlers.AddReview)
		}

		// Meal dates at restaurants, shown on the calendar popup
		schedules := api.Group("/schedules")
		{
			schedules.GET("", handlers.GetSchedules)
			schedules.POST("", handlers.CreateSchedule)
			schedules.DELETE("/:schedule_id", handlers.DeleteSchedule)
		}

		// Where the digest and nudges go: the phone's push token, the browser's
		// web push subscription
		notifications := api.Group("/notifications")
		{
			notifications.PUT("/token", handlers.SavePushToken)
			notifications.DELETE("/token", handlers.DeletePushToken)
			notifications.GET("/web/key", handlers.GetWebPushKey)
			notifications.PUT("/web", handlers.SaveWebPush)
			notifications.DELETE("/web", handlers.DeleteWebPush)
		}

		// The zone the caller's IP is in, which the web app shows times in
		api.GET("/timezone", handlers.GetTimeZone)
	}

	// Called by the user service while it deletes an account; the gateway only
	// passes /api/ through, so apps can't reach it
	r.DELETE("/internal/account", internal.AuthMiddleware(), handlers.DeleteAccountData)

	// The API gateway starts this service with -port; when that port is taken the
	// next free one is used, and the gateway is told which (see internal/listen.go)
	ln, err := internal.ListenFrom(*port)
	if err != nil {
		log.Fatalf("Could not open a port: %v", err)
	}

	log.Printf("Starting item server on port %d...", ln.Addr().(*net.TCPAddr).Port)
	if err := r.RunListener(ln); err != nil {
		log.Fatal(err)
	}
}
