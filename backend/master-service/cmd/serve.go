package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"master-service/controllers"
	"master-service/pkg/authclient"
	"master-service/pkg/database"
	"master-service/models"
	"master-service/pkg/kafka"
	"master-service/pkg/logger"
	"master-service/pkg/middleware"
	"master-service/pkg/orgmode"
	redisclient "master-service/pkg/redis"
	"master-service/pkg/reference"
	"master-service/pkg/validations"
	"master-service/routes"
	"master-service/services"
	departmentSvc "master-service/services/department"
	employeeSvc "master-service/services/employee"

	"github.com/gin-gonic/gin"
	"github.com/spf13/cobra"
	"go.uber.org/zap"
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the master-service HTTP server",
	Long:  `Start the master-service HTTP server`,
	RunE:  runServe,
}

func init() {
	rootCmd.AddCommand(serveCmd)
}

func runServe(cmd *cobra.Command, args []string) error {
	if err := initConfig(); err != nil {
		return err
	}
	// Checked before the logger exists, so the error is returned rather than logged.
	if err := cfg.ValidateJWT(); err != nil {
		return fmt.Errorf("refusing to start: %w", err)
	}
	if err := initLogger(); err != nil {
		return err
	}
	defer logger.Sync()

	db, err := database.NewPostgresConnection(&cfg.Database)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}

	// master-service has shipped pkg/middleware/auth.go since the start but
	// never applied it, so the organisational master data - companies,
	// departments and the full employee roster - was readable and writable by
	// anyone who could reach the gateway. Kong verifies no tokens for this
	// service, so this is the only check there is.
	//
	// Refuse to start without a secret rather than come up accepting any token.
	if strings.TrimSpace(cfg.JWT.Secret) == "" {
		return errors.New("jwt secret is empty: set JWT_SECRET (or jwt.secret in config.yaml)")
	}
	authMiddleware := middleware.NewAuthMiddleware(cfg.JWT.Secret)

	// Embedded reference data (provinces, kabupaten/kota, countries) is parsed
	// and validated once here; invalid data stops start-up instead of serving
	// partial lists or rejecting valid names later.
	refData, err := reference.Default()
	if err != nil {
		return fmt.Errorf("refusing to start: %w", err)
	}
	logger.Info("Reference data loaded",
		zap.String("regions_version", refData.RegionsVersion()),
		zap.String("countries_version", refData.CountriesVersion()))

	validator := validations.New()
	// Department events feed audit-service's annual plan sync. Best-effort: the
	// service runs without them if the broker is unreachable at start-up.
	var domainEvents *kafka.DomainPublisher
	if cfg.Kafka.Enabled {
		// Events go to the transactional outbox and are published by the relay, so
		// a broker that is down at start-up delays department events, it does not drop them.
		if err := db.AutoMigrate(&models.KafkaOutboxEvent{}); err != nil {
			return fmt.Errorf("migrate kafka outbox: %w", err)
		}
		domainEvents = kafka.NewDomainPublisher(db, cfg.Kafka.ServiceName)
		go kafka.NewRelay(db, cfg.Kafka.Brokers, kafka.TopicDepartments).Run(context.Background())
	}
	// Employees with an @aifl.co.id email get a login account in auth-service.
	// Without AUTH_SERVICE_URL those creates are refused, the rest still work.
	var accountClient employeeSvc.AccountClient
	if strings.TrimSpace(cfg.AuthService.URL) != "" {
		accountClient = authclient.NewClient(cfg.AuthService.URL, time.Duration(cfg.AuthService.TimeoutSeconds)*time.Second)
	}
	// Organisation structure mode, resolved once per process: flexible only
	// with ORG_STRUCTURE_MODE=flexible AND an existing org_levels table. No DDL here.
	orgMode := orgmode.Resolve(db, cfg.OrgStructure.FlexibleRequested(), func(msg string) {
		logger.Warn(msg)
	})
	logger.Info("Organisation structure mode", zap.String("mode", string(orgMode)))
	orgRoutes := routes.OrgRouteOptions{Flexible: orgMode.IsFlexible()}
	if orgMode.IsFlexible() {
		// Step-up token ids are consumed once in this tenant's own Redis DB.
		// Without Redis the level apply answers 503; nothing else depends on it.
		if rc, err := redisclient.NewRedisConnection(&cfg.Redis); err != nil {
			logger.Warn("redis unavailable: org level changes will answer 503", zap.Error(err))
		} else {
			orgRoutes.StepUpStore = middleware.RedisJTIStore{Client: rc.Client}
		}
	}
	var orgEvents departmentSvc.OrgEventPublisher
	if domainEvents != nil { // avoid a typed-nil interface
		orgEvents = domainEvents
	}
	serviceRegistry := services.NewServiceRegistry(db, domainEvents, accountClient, services.OrgOptions{Mode: orgMode, Events: orgEvents})
	if orgSvc, ok := serviceRegistry.GetDepartment().(departmentSvc.OrgDepartmentServiceInterface); ok {
		orgRoutes.Resync = orgSvc.Resync
	}
	controllerRegistry := controllers.NewControllerRegistry(serviceRegistry, validator)

	mode := strings.ToLower(cfg.Server.Mode)
	switch mode {
	case gin.DebugMode, gin.ReleaseMode, gin.TestMode:
		gin.SetMode(mode)
	default:
		gin.SetMode(gin.ReleaseMode)
	}

	router := gin.New()
	router.Use(
		middleware.RedactingLogger(),
		middleware.RecoveryMiddleware(),
		middleware.CORSMiddleware(),
		middleware.ResponseCache(),
	)
	routes.RegisterRoutes(router, controllerRegistry, serviceRegistry, db, authMiddleware, domainEvents, orgRoutes)

	if err := services.EnsureDataSourceSyncColumns(db); err != nil {
		logger.Warn("failed to ensure data source sync schedule columns", zap.Error(err))
	}
	schedulerCtx, cancelScheduler := context.WithCancel(context.Background())
	defer cancelScheduler()
	syncScheduler := services.NewDataSourceSyncScheduler(
		db,
		services.NewDataHubClient(),
		services.WithOnSyncSuccess(routes.TriggerExternalDBNLPSync),
	)
	go syncScheduler.Start(schedulerCtx)

	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	logger.Info("Starting master-service server", zap.String("addr", addr))

	server := &http.Server{
		Addr:         addr,
		Handler:      router,
		ReadTimeout:  time.Duration(cfg.Server.ReadTimeout) * time.Second,
		WriteTimeout: time.Duration(cfg.Server.ReadTimeout) * time.Second,
	}

	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("server stopped with error: %w", err)
	}

	return nil
}
