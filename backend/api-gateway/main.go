package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

// What a failed proxy call usually means, for the log
func proxyErrorHint(err error) string {
	var netErr net.Error
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return "nothing is listening there: the service isn't running, or runs on another port"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "it didn't answer in time: the service is stuck or overloaded"
	default:
		return "see the service's own log"
	}
}

// proxy sends the request to wherever s says it listens (see services.go)
func proxy(s *service) gin.HandlerFunc {
	proxy := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = "http"
			req.URL.Host = "127.0.0.1:" + strconv.Itoa(servicePort(s.name))
			if _, ok := req.Header["User-Agent"]; !ok {
				req.Header.Set("User-Agent", "") // keep Go's default out, like NewSingleHostReverseProxy
			}
		},
	}

	// The default handler only logs "http: proxy error: …"; name the service and the likely cause
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		if errors.Is(err, context.Canceled) {
			return // the client went away mid-request, not the service's fault
		}
		log.Printf("proxy: %s %s -> %s at %s failed: %v (%s)", r.Method, r.URL.Path, s.name, r.URL.Host, err, proxyErrorHint(err))
		fmt.Fprintf(w, `{"error":"%s is unavailable"}`, s.name)
	}

	return func(c *gin.Context) {
		// Still starting, or restarting after a crash
		if servicePort(s.name) == 0 {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": s.name + " is unavailable"})
			return
		}
		proxy.ServeHTTP(c.Writer, c.Request)
	}
}

func main() {
	_ = godotenv.Load(".env")
	setupLogging()

	r := gin.Default()

	// CORS Configuration (API Gateway handles all CORS)
	config := cors.DefaultConfig()
	config.AllowOrigins = []string{
		"http://localhost",
		"http://localhost:5173",
		"http://127.0.0.1:5173",
		"https://viettungvuong.github.io",
	}
	// Checked only when the list above doesn't match. Any port on this machine is
	// fine: Vite moves off 5173 when another project already holds it.
	config.AllowOriginFunc = func(origin string) bool {
		if u, err := url.Parse(origin); err == nil && u.Scheme == "http" &&
			(u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1") {
			return true
		}
		log.Printf("cors: rejected origin %s (add it to AllowOrigins in api-gateway/main.go)", origin)
		return false
	}
	config.AllowCredentials = true
	config.AllowMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}
	config.AllowHeaders = []string{"Origin", "Content-Type", "Accept", "Authorization", "ngrok-skip-browser-warning"}
	r.Use(cors.New(config))

	r.GET("/", func(c *gin.Context) {
		c.JSON(200, gin.H{"message": "EmIuMuaGi API Gateway is running"})
	})

	// Redirect based on endpoints
	r.Any("/api/auth/*path", proxy(userService))
	r.Any("/api/partner", proxy(userService))
	r.Any("/api/partner/*path", proxy(userService))
	r.Any("/api/me", proxy(userService))
	r.Any("/api/items", proxy(itemService))
	r.Any("/api/items/*path", proxy(itemService))
	r.Any("/api/history", proxy(itemService))
	r.Any("/api/history/*path", proxy(itemService))
	r.Any("/api/schedules", proxy(itemService))
	r.Any("/api/schedules/*path", proxy(itemService))
	r.Any("/api/notifications/*path", proxy(itemService))
	r.Any("/api/timezone", proxy(itemService))
	r.Any("/api/parse/*path", proxy(aiService)) // WebSocket, ReverseProxy passes the upgrade through

	// Fallback custom matcher just in case
	r.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/api/auth") || strings.HasPrefix(path, "/api/partner") || path == "/api/me" {
			proxy(userService)(c)
			return
		}
		if strings.HasPrefix(path, "/api/items") || strings.HasPrefix(path, "/api/history") || strings.HasPrefix(path, "/api/schedules") ||
			strings.HasPrefix(path, "/api/notifications") || path == "/api/timezone" {
			proxy(itemService)(c)
			return
		}
		if strings.HasPrefix(path, "/api/parse") {
			proxy(aiService)(c)
			return
		}
		c.JSON(http.StatusNotFound, gin.H{"error": "API route not found on gateway"})
	})

	// Which port each service ended up on, for checking from this machine
	// (nginx only passes /api/ through)
	r.GET("/_gateway/services", func(c *gin.Context) {
		c.JSON(http.StatusOK, servicePorts())
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8000"
	}

	// Ctrl+C or pm2 stopping the gateway stops the services too
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var running sync.WaitGroup
	for _, s := range services {
		running.Add(1)
		go func() {
			defer running.Done()
			s.supervise(ctx)
		}()
	}

	// The gateway keeps its own port: the apps, Vite and nginx all point at it
	server := &http.Server{Addr: "0.0.0.0:" + port, Handler: r}
	go func() {
		log.Printf("Starting API Gateway on port %s...", port)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("API Gateway could not serve on port %s: %v", port, err)
			stop()
		}
	}()

	<-ctx.Done()
	log.Println("Stopping the API Gateway and its services...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdownCtx)
	running.Wait()
}
