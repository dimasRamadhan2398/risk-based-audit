package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"risk-service/controllers"
	"risk-service/middleware"
	"risk-service/models"
	"risk-service/pkg/database"
	"risk-service/pkg/kafka"
	"risk-service/pkg/masterclient"
	"risk-service/repositories"
	"risk-service/routes"
	"risk-service/services"
	riskimports "risk-service/services/imports"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start risk-service HTTP server",
	RunE:  runServe,
}

func init() {
	rootCmd.AddCommand(serveCmd)
}

// seedOnBoot reports whether the demo seeders should run at startup.
// Unset or unparseable means true, preserving the historical behaviour.
func seedOnBoot() bool {
	v, ok := os.LookupEnv("SEED_ON_BOOT")
	if !ok {
		return true
	}
	enabled, err := strconv.ParseBool(v)
	if err != nil {
		log.Printf("Warning: SEED_ON_BOOT=%q is not a boolean, defaulting to enabled", v)
		return true
	}
	return enabled
}

func runServe(cmd *cobra.Command, args []string) error {
	if err := initConfig(); err != nil {
		return err
	}
	if err := cfg.ValidateJWT(); err != nil {
		log.Fatalf("refusing to start: %v", err)
	}
	if err := initLogger(); err != nil {
		return err
	}

	db, err := database.NewPostgresConnection(&cfg.Database)
	if err != nil {
		log.Printf("Failed to connect to database: %v", err)
		return err
	}

	// Built before anything listens: a missing secret must stop the service, not
	// leave it serving the risk register unauthenticated the way it used to.
	authMiddleware, err := middleware.NewAuthMiddleware(cfg.JWT.Secret)
	if err != nil {
		log.Printf("Refusing to start risk-service: %v", err)
		return err
	}

	// Boot-time demo seeding.
	//
	// This used to run unconditionally, which made a clean-slate tenant
	// impossible: any freshly migrated risk database came up holding ~570 rows
	// of sample data (risk profiles, registers, assessments, audit universe)
	// the moment the container started — regardless of whether the operator
	// asked for demo data. Provisioning a client instance would hand them
	// someone else's example risks.
	//
	// Defaults to enabled so the shared dev and prod stacks keep behaving as
	// they always have. Tenant stacks set SEED_ON_BOOT=false.
	if seedOnBoot() {
		// Seed initial risks if the DB is empty
		if err := seedInitialRisks(db); err != nil {
			log.Printf("Warning: Seeding failed: %v", err)
		}

		// Seed initial appetite statements if empty
		if err := seedInitialAppetite(db); err != nil {
			log.Printf("Warning: Appetite seeding failed: %v", err)
		}

		// Seed initial risk factors and audit universe if empty
		if err := seedRiskFactorsAndUniverse(db); err != nil {
			log.Printf("Warning: Risk Factors & Universe seeding failed: %v", err)
		}
	} else {
		log.Println("SEED_ON_BOOT=false: skipping demo risk seeding (clean slate)")
	}

	r := gin.New()
	r.Use(gin.Recovery(), middleware.RedactingLogger())

	r.Use(func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if c.Writer.Header().Get("Access-Control-Allow-Origin") == "" {
			if origin != "" {
				c.Writer.Header().Set("Access-Control-Allow-Origin", origin)
			} else {
				c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
			}
		}
		c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With")
		c.Writer.Header().Set("Access-Control-Expose-Headers", "Content-Length, Cache-Control, ETag, Last-Modified, Expires")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	})

	// Add response caching middleware for dashboard endpoints
	r.Use(middleware.ResponseCache())

	// Seed initial RCM matrix items if empty
	if seedOnBoot() {
		if err := seedInitialRCM(db); err != nil {
			log.Printf("Warning: RCM seeding failed: %v", err)
		}
	}

	// Initialize Layers
	riskRepo := repositories.NewRiskRepository(db)
	mitigationRepo := repositories.NewMitigationRepository(db)

	// Branches on the Corporate Risk Profile come from this stack's Location
	// master (master-service), never from a hardcoded list.
	locationClient := masterclient.NewClient(
		cfg.MasterService.BaseURL(),
		time.Duration(cfg.MasterService.TimeoutSeconds)*time.Second,
		time.Duration(cfg.MasterService.CacheTTLSeconds)*time.Second,
	)
	log.Printf("Location master: %s/api/v1/locations", locationClient.BaseURL())
	// Caller department (for department-scoped audit universe edits) and
	// department names, from the same master-service, cached 60s.
	deptClient := masterclient.NewDepartmentClient(
		cfg.MasterService.BaseURL(),
		time.Duration(cfg.MasterService.TimeoutSeconds)*time.Second,
		time.Duration(cfg.MasterService.CacheTTLSeconds)*time.Second,
	)
	empClient := masterclient.NewEmployeeClient(
		cfg.MasterService.BaseURL(),
		time.Duration(cfg.MasterService.TimeoutSeconds)*time.Second,
		time.Duration(cfg.MasterService.CacheTTLSeconds)*time.Second,
	)

	riskServ := services.NewRiskService(riskRepo, locationClient)
	mitigationServ := services.NewMitigationService(mitigationRepo)

	riskCtrl := controllers.NewRiskController(riskServ)
	mitigationCtrl := controllers.NewMitigationController(mitigationServ)
	// Audit Universe events feed audit-service's annual plan sync. Best-effort:
	// if the broker is unreachable at start-up the service still serves the
	// universe, and POST /audit-universe/events/resync repairs the gap later.
	var universeEvents *kafka.Publisher
	if cfg.Kafka.Enabled {
		// Events go to the transactional outbox and are published by the relay,
		// so the broker being down at start-up delays events, it does not drop them.
		if err := db.AutoMigrate(&models.KafkaOutboxEvent{}); err != nil {
			return fmt.Errorf("migrate kafka outbox: %w", err)
		}
		universeEvents = kafka.NewPublisher(db, cfg.Kafka.ServiceName)
		go kafka.NewRelay(db, cfg.Kafka.Brokers, kafka.TopicAuditUniverse).Run(context.Background())
	}
	auditUniverseCtrl := controllers.NewAuditUniverseController(db, universeEvents, deptClient)
	// Weight changes re-score year rows, so this controller publishes too.
	riskFactorCtrl := controllers.NewRiskFactorController(db, universeEvents)
	rcmCtrl := controllers.NewRCMController(db, deptClient, locationClient)

	// Register Routes
	riskRoute := routes.NewRiskRoute(riskCtrl, mitigationCtrl, riskFactorCtrl, auditUniverseCtrl, rcmCtrl, &r.RouterGroup, authMiddleware).
		WithImports(riskimports.Deps{
			DB:                db,
			RiskService:       riskServ,
			MitigationService: mitigationServ,
			Departments:       deptClient,
			Locations:         locationClient,
			Employees:         empClient,
			UniverseEvents:    universeEvents,
		})
	riskRoute.Run()

	// Risk Appetite Handlers (Migrated to Gin)
	//
	// These hang off the engine rather than the authenticated group in
	// routes.Run, so they need the middleware applied explicitly - otherwise
	// the appetite thresholds stay anonymously writable.
	riskAppetite := r.Group("/api/v1/risk-appetite")
	riskAppetite.Use(authMiddleware.Authenticate(), middleware.DenyViewerWrites())

	riskAppetite.GET("", func(c *gin.Context) {
		var appetites []models.RiskAppetite
		if err := db.Order("created_at desc").Find(&appetites).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to query risk appetites: " + err.Error()})
			return
		}
		c.JSON(http.StatusOK, appetites)
	})

	riskAppetite.POST("", func(c *gin.Context) {
		var req models.RiskAppetite
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
			return
		}
		req.ID = uuid.New()
		if req.Status == "" {
			req.Status = models.RiskAppetiteStatusDraft
		}
		if err := db.Create(&req).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create risk appetite: " + err.Error()})
			return
		}
		c.JSON(http.StatusCreated, req)
	})

	riskAppetite.PUT("/:id", func(c *gin.Context) {
		idStr := c.Param("id")
		appID, err := uuid.Parse(idStr)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid risk appetite ID format"})
			return
		}

		var req models.RiskAppetite
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
			return
		}

		var appetite models.RiskAppetite
		if err := db.First(&appetite, "id = ?", appID).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Risk appetite not found"})
			return
		}

		// Update fields
		appetite.Statement = req.Statement
		appetite.ThresholdLimit = req.ThresholdLimit
		appetite.Status = req.Status

		if err := db.Save(&appetite).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update risk appetite: " + err.Error()})
			return
		}
		c.JSON(http.StatusOK, appetite)
	})

	riskAppetite.DELETE("/:id", func(c *gin.Context) {
		idStr := c.Param("id")
		appID, err := uuid.Parse(idStr)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid risk appetite ID format"})
			return
		}

		var appetite models.RiskAppetite
		if err := db.First(&appetite, "id = ?", appID).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Risk appetite not found"})
			return
		}

		if err := db.Delete(&appetite).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete risk appetite: " + err.Error()})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Risk appetite deleted successfully",
		})
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8002"
	}

	addr := ":" + port
	log.Printf("Starting risk-service HTTP server on %s", addr)

	return r.Run(addr)
}

func seedInitialAppetite(db *gorm.DB) error {
	var count int64
	db.Model(&models.RiskAppetite{}).Count(&count)
	if count > 0 {
		return nil
	}

	log.Println("Seeding initial risk appetite statements...")
	seeds := []models.RiskAppetite{
		{
			ID:             uuid.New(),
			Statement:      "Risiko tingkat Low dan Low to Moderate dapat diterima dan tidak perlu dilakukan mitigasi risiko.",
			ThresholdLimit: 10.00,
			Status:         models.RiskAppetiteStatusApproved,
		},
		{
			ID:             uuid.New(),
			Statement:      "Risiko tingkat Moderate, Moderate to High, dan High harus ditangani dengan melakukan mitigasi risiko yang tepat untuk menurunkan tingkat risiko.",
			ThresholdLimit: 15.00,
			Status:         models.RiskAppetiteStatusApproved,
		},
	}

	for _, s := range seeds {
		if err := db.Create(&s).Error; err != nil {
			return err
		}
	}
	return nil
}

func seedInitialRCM(db *gorm.DB) error {
	var count int64
	db.Model(&models.RiskControlMatrix{}).Count(&count)
	if count > 0 {
		return nil
	}

	log.Println("Seeding initial Risk Control Matrix (RCM) entries...")
	seeds := []models.RiskControlMatrix{
		{
			ID:                           uuid.New(),
			RiskCode:                     "FIN-001",
			RiskEvent:                    "Target pendapatan dan laba tidak tercapai",
			ControlCode:                  "CTL-FIN-01",
			ControlDescription:          "Review bulanan pencapaian KPI sales dan monitoring piutang usaha.",
			ControlType:                 "Detective",
			ControlOwner:                 "Finance Manager",
			Department:                   "Head Office",
			Year:                         2026,
			DesignEffectivenessWeight:    20.0,
			DesignEffectivenessRating:    4,
			OperatingEffectivenessWeight: 20.0,
			OperatingEffectivenessRating: 3,
			CoverageCompletenessWeight:   20.0,
			CoverageCompletenessRating:   4,
			TimelinessWeight:             20.0,
			TimelinessRating:             3,
			AutomationMonitoringWeight:   20.0,
			AutomationMonitoringRating:   2,
			InherentRisk:                 20,
			ResidualRisk:                 8,
			Notes:                        "Internal control cukup efektif namun automasi monitoring perlu ditingkatkan.",
		},
		{
			ID:                           uuid.New(),
			RiskCode:                     "TEC-003",
			RiskEvent:                    "Ancaman terhadap Cyber Security dan perlindungan data pribadi",
			ControlCode:                  "CTL-TEC-02",
			ControlDescription:          "Implementasi Multi-Factor Authentication (MFA) & vulnerability scanning mingguan.",
			ControlType:                 "Preventive",
			ControlOwner:                 "IT Security Lead",
			Department:                   "Head Office",
			Year:                         2026,
			DesignEffectivenessWeight:    20.0,
			DesignEffectivenessRating:    5,
			OperatingEffectivenessWeight: 20.0,
			OperatingEffectivenessRating: 4,
			CoverageCompletenessWeight:   20.0,
			CoverageCompletenessRating:   4,
			TimelinessWeight:             20.0,
			TimelinessRating:             5,
			AutomationMonitoringWeight:   20.0,
			AutomationMonitoringRating:   4,
			InherentRisk:                 20,
			ResidualRisk:                 8,
			Notes:                        "Kontrol keamanan berjalan secara otomatis dan rutin dievaluasi.",
		},
		{
			ID:                           uuid.New(),
			RiskCode:                     "FIN-004",
			RiskEvent:                    "Terjadinya fraud atau penyalahgunaan wewenang internal",
			ControlCode:                  "CTL-FIN-02",
			ControlDescription:          "Dual approval pada sistem transaksi pembayaran di atas Rp 50 juta & audit mendadak.",
			ControlType:                 "Preventive",
			ControlOwner:                 "Head of Internal Audit",
			Department:                   "Head Office",
			Year:                         2026,
			DesignEffectivenessWeight:    20.0,
			DesignEffectivenessRating:    4,
			OperatingEffectivenessWeight: 20.0,
			OperatingEffectivenessRating: 3,
			CoverageCompletenessWeight:   20.0,
			CoverageCompletenessRating:   3,
			TimelinessWeight:             20.0,
			TimelinessRating:             4,
			AutomationMonitoringWeight:   20.0,
			AutomationMonitoringRating:   3,
			InherentRisk:                 20,
			ResidualRisk:                 8,
			Notes:                        "SOP otorisasi berjalan, perlu tindak lanjut log audit elektronik.",
		},
	}

	for _, s := range seeds {
		s.CalculateWeightedScore()
		if err := db.Create(&s).Error; err != nil {
			return err
		}
	}
	return nil
}

