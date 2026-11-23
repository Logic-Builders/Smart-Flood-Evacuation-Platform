package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"github.com/logicbuilders/flood-evacuation-backend/config"
	"github.com/logicbuilders/flood-evacuation-backend/database"
	"github.com/logicbuilders/flood-evacuation-backend/internal/application/dams"
	"github.com/logicbuilders/flood-evacuation-backend/internal/application/floodhub"
	"github.com/logicbuilders/flood-evacuation-backend/internal/application/floodzones"
	"github.com/logicbuilders/flood-evacuation-backend/internal/application/reports"
	"github.com/logicbuilders/flood-evacuation-backend/internal/application/routing"
	"github.com/logicbuilders/flood-evacuation-backend/internal/application/weather"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/external"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories/postgres"
	"github.com/logicbuilders/flood-evacuation-backend/internal/interfaces/http/handlers"
	"github.com/logicbuilders/flood-evacuation-backend/internal/interfaces/http/middleware"
	jwtutil "github.com/logicbuilders/flood-evacuation-backend/pkg/jwt"
)

const maintenanceInterval = time.Minute

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, reading from environment")
	}

	// `api migrate` applies the database migrations and exits (used by docker compose
	// and for deployments that run migrations as a separate step).
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		os.Exit(runMigrateCommand())
	}

	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}
	if err := jwtutil.Init(cfg.JWTSecret); err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}
	if cfg.IsDevelopment() {
		log.Println("[config] APP_ENV=development: built-in development defaults are allowed. Never deploy like this.")
	}
	if cfg.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}

	pool, err := postgres.NewPool(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("failed to connect to db: %v", err)
	}
	defer pool.Close()

	if cfg.AutoMigrate {
		if _, err := database.Migrate(context.Background(), pool); err != nil {
			log.Fatalf("database migration failed: %v", err)
		}
	}

	reportRepo := postgres.NewPostgresReportRepository(pool)
	reportService := reports.NewReportService(reportRepo)
	reportHandler := handlers.NewReportHandler(reportService)

	authHandler, err := handlers.NewAuthHandler(cfg)
	if err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}

	roadRepo := postgres.NewPostgresRoadRepository(pool)
	routingService := routing.NewRoutingService(roadRepo, routing.Options{
		MaxSnapKM: cfg.MaxSnapKM,
		SpeedKMH:  cfg.RouteSpeedKMH,
	})
	routeHandler := handlers.NewRouteHandler(routingService, reportService, roadRepo)

	floodZoneRepo := postgres.NewPostgresFloodZoneRepository(pool)
	floodZoneService := floodzones.NewFloodZoneService(floodZoneRepo, roadRepo)
	floodZoneService.SetChangeHook(routingService.Invalidate)
	floodZoneHandler := handlers.NewFloodZoneHandler(floodZoneService)

	weatherRepo := postgres.NewPostgresWeatherRepository(pool)
	weatherService := weather.NewWeatherService(weatherRepo)
	weatherHandler := handlers.NewWeatherHandler(weatherService)

	damRepo := postgres.NewPostgresDamRepository(pool)
	damService := dams.NewDamService(damRepo, roadRepo)
	damService.SetChangeHook(routingService.Invalidate)
	damHandler := handlers.NewDamHandler(damService)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.FloodHubAPIKey == "" {
		log.Println("[floodhub] no API key set — flood zones remain manual-only (set GOOGLE_FLOOD_HUB_API_KEY in .env to enable)")
	} else {
		floodHubAdapter := external.NewGoogleFloodAdapter(cfg.FloodHubAPIKey)
		poller := floodhub.NewPoller(floodHubAdapter, floodZoneService)
		go poller.Run(ctx)
	}
	go runMaintenance(ctx, roadRepo, routingService)

	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())
	if err := router.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		log.Fatalf("invalid TRUSTED_PROXIES: %v", err)
	}
	router.Use(middleware.CORS(cfg.CORSOrigin), middleware.MaxBody(64<<10))

	router.GET("/health", healthHandler(pool, routingService))
	router.POST("/auth/login", middleware.RateLimit(10, time.Minute), authHandler.Login)

	v1 := router.Group("/api/v1")
	{
		v1.POST("/reports", middleware.RateLimit(20, time.Minute), reportHandler.Submit)
		v1.GET("/reports/active", reportHandler.GetActive)
		v1.GET("/network", routeHandler.GetNetwork)
		v1.POST("/route", routeHandler.PostRoute)
		v1.GET("/route", routeHandler.GetRoute)
		v1.GET("/flood-zones", floodZoneHandler.GetActive)
		v1.GET("/weather", weatherHandler.GetRecent)
		v1.GET("/dams", damHandler.GetAll)
	}

	admin := v1.Group("/admin")
	admin.Use(middleware.RequireAuth(), middleware.RequireRole("ADMIN"))
	{
		admin.GET("/reports/pending", reportHandler.GetPending)
		admin.PATCH("/reports/:id/approve", reportHandler.Approve)
		admin.PATCH("/reports/:id/reject", reportHandler.Reject)
		admin.PATCH("/reports/:id/archive", reportHandler.Archive)
		admin.PATCH("/flood-zones/:id/deactivate", floodZoneHandler.Deactivate)
		admin.POST("/flood-zones", floodZoneHandler.Create)
		admin.POST("/weather", weatherHandler.Record)
		admin.POST("/dams", damHandler.Create)
		admin.PATCH("/dams/:id", damHandler.Update)
		admin.POST("/dams/:id/alert", damHandler.SetAlert)
		admin.DELETE("/dams/:id/alert", damHandler.ClearAlert)
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("Server starting on port %s (env=%s)", cfg.Port, cfg.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Server failed to start: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("Shutting down...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
}

// runMigrateCommand connects (waiting briefly for a database that is still starting),
// applies pending migrations and returns the process exit code.
func runMigrateCommand() int {
	cfg := config.Load()
	var lastErr error
	for attempt := 1; attempt <= 15; attempt++ {
		pool, err := postgres.NewPool(cfg.DatabaseURL)
		if err != nil {
			lastErr = err
			log.Printf("database not ready (%d/15): %v", attempt, err)
			time.Sleep(2 * time.Second)
			continue
		}
		ran, err := database.Migrate(context.Background(), pool)
		pool.Close()
		if err != nil {
			log.Printf("migration failed: %v", err)
			return 1
		}
		log.Printf("migrations complete (%d applied)", len(ran))
		return 0
	}
	log.Printf("could not connect to the database: %v", lastErr)
	return 1
}

// healthHandler reports liveness plus whether the database and the road network
// are usable. It returns 503 only when the database is unreachable; a network
// that has not been imported yet is reported as "degraded" so the service can
// still start and be fixed.
func healthHandler(pool interface{ Ping(context.Context) error }, routingService *routing.RoutingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()
		if err := pool.Ping(ctx); err != nil {
			log.Printf("[health] database unreachable: %v", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"status":   "unavailable",
				"message":  "database is unreachable",
				"database": "down",
			})
			return
		}

		body := gin.H{"status": "ok", "message": "Flood Evacuation API is running", "database": "ok"}
		stats, err := routingService.Stats()
		if err != nil {
			body["status"] = "degraded"
			body["road_network"] = gin.H{"loaded": false, "problem": err.Error()}
		} else {
			body["road_network"] = gin.H{
				"loaded":         true,
				"segments":       stats.Segments,
				"nodes":          stats.Nodes,
				"routable_nodes": stats.MainlandNodes,
				"loaded_at":      stats.BuiltAt.UTC().Format(time.RFC3339),
			}
		}
		c.JSON(http.StatusOK, body)
	}
}

// runMaintenance retires expired data and re-derives road conditions from the
// active hazards every minute. It makes the system self-healing: expired flood
// zones reopen their roads, and a road update that failed earlier is retried.
func runMaintenance(ctx context.Context, roadRepo repositories.RoadRepository, routingService *routing.RoutingService) {
	run := func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[maintenance] pass panicked (recovered): %v", r)
			}
		}()
		if err := roadRepo.ArchiveExpired(); err != nil {
			log.Printf("[maintenance] %v", err)
		}
		changed, err := roadRepo.RecomputeConditions()
		if err != nil {
			log.Printf("[maintenance] %v", err)
			return
		}
		if changed > 0 {
			log.Printf("[maintenance] %d road(s) changed condition", changed)
			routingService.Invalidate()
		}
	}

	run()
	ticker := time.NewTicker(maintenanceInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
