package routes

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"master-service/models"
	"master-service/pkg/datasource"
	"master-service/services"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Data source handlers, extracted from RegisterRoutes so they can be tested with httptest.

func dataSourceCreate(db *gorm.DB, dh *services.DataHubClient) gin.HandlerFunc {
	return func(c *gin.Context) {
		var conn models.DataSourceConnection
		if err := c.ShouldBindJSON(&conn); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		if conn.ID == uuid.Nil {
			conn.ID = uuid.New()
		}
		if conn.Status == "" {
			conn.Status = "Connected"
		}
		if conn.LastSync == "" {
			conn.LastSync = "Just configured"
		}
		conn.SyncSchedule = models.NormalizeSyncSchedule(conn.SyncSchedule)
		conn.MaxRowsPerSync = models.NormalizeRowLimit(conn.MaxRowsPerSync)
		conn.NextSyncAt = models.ComputeNextSyncAt(conn.SyncSchedule, time.Now().UTC())
		if err := applyDataSourceSSL(&conn, conn.SSLRootCert); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}

		if err := db.Create(&conn).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to create data source: " + err.Error()})
			return
		}

		// Register in Data Hub synchronously so a failure reaches the caller.
		hubErr := registerDataSourceInHub(db, dh, &conn)

		log := models.DataSourceActivityLog{
			ID:             uuid.New(),
			ConnectionID:   conn.ID,
			ConnectionName: conn.Name,
			Type:           conn.Type,
			Event:          "Connection Created",
			Status:         "SUCCESS",
			Records:        0,
			Duration:       "0.1s",
			Timestamp:      time.Now().Format("15:04:05"),
		}
		if hubErr != nil {
			log.Status = "FAILED"
			log.Event = "Connection Created (Data Hub registration failed)"
		}
		db.Create(&log)

		resp := gin.H{"success": true, "data": conn, "dataHubRegistered": hubErr == nil}
		if hubErr != nil {
			resp["dataHubError"] = hubErr.Error()
		}
		c.JSON(http.StatusCreated, resp)
	}
}

func dataSourceUpdate(db *gorm.DB, dh *services.DataHubClient) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid ID format"})
			return
		}
		var existing models.DataSourceConnection
		if err := db.First(&existing, "id = ?", id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Data source connection not found"})
			return
		}

		var req models.DataSourceConnection
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}

		existing.Name = req.Name
		existing.Type = req.Type
		existing.Host = req.Host
		existing.Port = req.Port
		existing.Database = req.Database
		existing.Environment = req.Environment
		if req.Status != "" {
			existing.Status = req.Status
		}
		existing.SyncSchedule = models.NormalizeSyncSchedule(req.SyncSchedule)
		existing.MaxRowsPerSync = models.NormalizeRowLimit(req.MaxRowsPerSync)
		existing.NextSyncAt = models.ComputeNextSyncAt(existing.SyncSchedule, time.Now().UTC())
		existing.SSLMode = req.SSLMode
		existing.SSL = req.SSL
		if err := applyDataSourceSSL(&existing, req.SSLRootCert); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		existing.Username = req.Username
		if req.Password != "" {
			existing.Password = req.Password
		}
		if req.Scopes != nil {
			existing.Scopes = req.Scopes
		}
		if req.DataMappings != nil {
			existing.DataMappings = req.DataMappings
		}

		if err := db.Save(&existing).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to update data source: " + err.Error()})
			return
		}

		// Update registration in Data Hub synchronously so a failure reaches the caller.
		hubErr := registerDataSourceInHub(db, dh, &existing)
		resp := gin.H{"success": true, "data": existing, "dataHubRegistered": hubErr == nil}
		if hubErr != nil {
			resp["dataHubError"] = hubErr.Error()
		}
		c.JSON(http.StatusOK, resp)
	}
}

func dataSourceTestAdhoc() gin.HandlerFunc {
	return func(c *gin.Context) {
		type TestRequest struct {
			Host        string `json:"host"`
			Port        int    `json:"port"`
			SSL         bool   `json:"ssl"`
			SSLMode     string `json:"sslMode"`
			SSLRootCert string `json:"sslRootCert"`
		}
		var req TestRequest
		c.ShouldBindJSON(&req)

		if req.Host == "" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Please enter a valid Host / Server IP address."})
			return
		}

		if req.Port == 0 {
			req.Port = 5432
		}

		target := net.JoinHostPort(req.Host, strconv.Itoa(req.Port))

		// SSL requested: run the same SSLRequest + TLS handshake the data source would use.
		// No plaintext fallback: a server that refuses SSL fails the test.
		sslMode, err := datasource.NormalizeSSLMode(req.SSL, req.SSLMode)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		if err := datasource.ValidateSSLConfig(sslMode, req.SSLRootCert); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		if sslMode != datasource.SSLModeDisable {
			if err := datasource.ProbePostgresTLS(c.Request.Context(), req.Host, req.Port, sslMode, req.SSLRootCert, 5*time.Second); err != nil {
				c.JSON(http.StatusOK, gin.H{"success": false, "message": "Connection test failed: " + err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"success": true, "message": fmt.Sprintf("TLS handshake to %s succeeded (ssl_mode=%s).", target, sslMode)})
			return
		}

		start := time.Now()
		err = datasource.DialPostgresTCP(c.Request.Context(), req.Host, req.Port, 2*time.Second)
		durationMs := time.Since(start).Milliseconds()

		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": fmt.Sprintf("Connection test failed: could not reach %s (after %dms): %v", target, durationMs, err),
			})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": fmt.Sprintf("Connection handshake to %s succeeded (latency %dms).", target, durationMs),
		})
	}
}

func dataSourceTestByID(db *gorm.DB, dh ...*services.DataHubClient) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid ID format"})
			return
		}
		var conn models.DataSourceConnection
		if err := db.First(&conn, "id = ?", id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Data source connection not found"})
			return
		}

		if mode, _ := datasource.NormalizeSSLMode(conn.SSL, conn.SSLMode); mode != datasource.SSLModeDisable {
			if err := datasource.ProbePostgresTLS(c.Request.Context(), conn.Host, conn.Port, mode, conn.SSLRootCert, 5*time.Second); err != nil {
				conn.Status = "Error"
				conn.LastError = err.Error()
				db.Save(&conn)
				c.JSON(http.StatusOK, gin.H{"success": false, "message": "Connection test failed: " + err.Error(), "data": conn})
				return
			}
		} else {
			if err := datasource.DialPostgresTCP(c.Request.Context(), conn.Host, conn.Port, 3*time.Second); err != nil {
				conn.Status = "Error"
				conn.LastError = err.Error()
				db.Save(&conn)
				c.JSON(http.StatusOK, gin.H{"success": false, "message": "Connection test failed: " + err.Error(), "data": conn})
				return
			}
		}

		conn.Status = "Connected"
		conn.LastError = ""
		conn.LastSync = "Just now"
		db.Save(&conn)

		if len(dh) > 0 && dh[0] != nil {
			_ = syncSourceToHubSSLStrict(db, dh[0], &conn)
		}

		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": fmt.Sprintf("Successfully connected to %s at %s:%d (Database: %s).", conn.Name, conn.Host, conn.Port, conn.Database),
			"data":    conn,
		})
	}
}

const dataSourceSyncCooldown = 60 * time.Second

type syncCooldownTracker struct {
	mu       sync.Mutex
	window   time.Duration
	lastRun  map[string]time.Time
	inFlight map[string]bool
	nowFunc  func() time.Time
}

func newSyncCooldownTracker(window time.Duration) *syncCooldownTracker {
	return &syncCooldownTracker{
		window:   window,
		lastRun:  make(map[string]time.Time),
		inFlight: make(map[string]bool),
		nowFunc:  time.Now,
	}
}

func (t *syncCooldownTracker) tryStart(key string) (int, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.inFlight[key] {
		rem := int(math.Ceil(t.window.Seconds()))
		if rem < 1 {
			rem = 1
		}
		return rem, false
	}
	if last, ok := t.lastRun[key]; ok {
		elapsed := t.nowFunc().Sub(last)
		if elapsed < t.window {
			rem := int(math.Ceil((t.window - elapsed).Seconds()))
			if rem < 1 {
				rem = 1
			}
			return rem, false
		}
	}
	t.inFlight[key] = true
	return 0, true
}

func (t *syncCooldownTracker) finish(key string, applyCooldown bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.inFlight, key)
	if applyCooldown {
		t.lastRun[key] = t.nowFunc()
	}
}

func dataSourceSync(db *gorm.DB, dh *services.DataHubClient, tracker *syncCooldownTracker) gin.HandlerFunc {
	return func(c *gin.Context) {
		startedAt := time.Now()
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid ID format"})
			return
		}
		var conn models.DataSourceConnection
		if err := db.First(&conn, "id = ?", id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Data source connection not found"})
			return
		}

		if tracker != nil {
			if rem, ok := tracker.tryStart(id.String()); !ok {
				c.Header("Retry-After", strconv.Itoa(rem))
				c.JSON(http.StatusTooManyRequests, gin.H{
					"success":          false,
					"message":          fmt.Sprintf("Sync sedang dalam jeda anti-spam. Silakan tunggu %d detik sebelum melakukan sinkronisasi lagi.", rem),
					"retry_after":      rem,
					"cooldown_seconds": int(tracker.window.Seconds()),
				})
				return
			}
		}

		// Ensure source is registered in Data Hub (any Hub error aborts sync honestly)
		if hubErr := registerDataSourceInHub(db, dh, &conn); hubErr != nil {
			if tracker != nil {
				tracker.finish(id.String(), false)
			}
			failLog := models.DataSourceActivityLog{
				ID:             uuid.New(),
				ConnectionID:   conn.ID,
				ConnectionName: conn.Name,
				Type:           conn.Type,
				Event:          "Manual Triggered Sync (Data Hub Unreachable / Registration Failed)",
				Status:         "FAILED",
				Records:        0,
				Duration:       fmt.Sprintf("%.1fs", time.Since(startedAt).Seconds()),
				Timestamp:      time.Now().Format("15:04:05"),
			}
			db.Create(&failLog)
			c.JSON(http.StatusBadGateway, gin.H{
				"success":      false,
				"message":      "Data Hub registration failed: " + hubErr.Error(),
				"dataHubError": hubErr.Error(),
				"data":         conn,
			})
			return
		}

		// Trigger real Data Hub ingest
		ingestRes, err := dh.TriggerIngest([]string{id.String()}, "selected")
		if err != nil {
			if tracker != nil {
				tracker.finish(id.String(), false)
			}
			conn.Status = "Error"
			conn.LastError = "Data Hub ingest failed: " + err.Error()
			db.Save(&conn)

			failLog := models.DataSourceActivityLog{
				ID:             uuid.New(),
				ConnectionID:   conn.ID,
				ConnectionName: conn.Name,
				Type:           conn.Type,
				Event:          "Manual Triggered Sync (Ingest Failed)",
				Status:         "FAILED",
				Records:        0,
				Duration:       fmt.Sprintf("%.1fs", time.Since(startedAt).Seconds()),
				Timestamp:      time.Now().Format("15:04:05"),
			}
			db.Create(&failLog)

			c.JSON(http.StatusBadGateway, gin.H{
				"success":      false,
				"message":      "Data Hub ingest failed: " + err.Error(),
				"dataHubError": err.Error(),
				"data":         conn,
			})
			return
		}

		if tracker != nil {
			tracker.finish(id.String(), true)
		}

		var jobID string
		if ingestRes != nil {
			if jid, ok := ingestRes["job_id"].(string); ok {
				jobID = jid
			}
		}

		now := time.Now().UTC()
		conn.SyncSchedule = models.NormalizeSyncSchedule(conn.SyncSchedule)
		conn.Status = "Connected"
		conn.LastSync = "Just now"
		conn.LastSyncedAt = &now
		conn.NextSyncAt = models.ComputeNextSyncAt(conn.SyncSchedule, now)
		conn.LastError = ""
		db.Save(&conn)

		logEntry := models.DataSourceActivityLog{
			ID:             uuid.New(),
			ConnectionID:   conn.ID,
			ConnectionName: conn.Name,
			Type:           conn.Type,
			Event:          "Manual Triggered Sync (Data Hub Job Queued)",
			Status:         "SUCCESS",
			Records:        0,
			Duration:       fmt.Sprintf("%.1fs", time.Since(startedAt).Seconds()),
			Timestamp:      time.Now().Format("15:04:05"),
		}
		db.Create(&logEntry)

		cooldownSec := int(dataSourceSyncCooldown.Seconds())
		if tracker != nil {
			cooldownSec = int(tracker.window.Seconds())
		}
		c.JSON(http.StatusOK, gin.H{
			"success":          true,
			"message":          fmt.Sprintf("Real ingestion job queued in Data Hub for %s.", conn.Name),
			"job_id":           jobID,
			"log_id":           logEntry.ID,
			"cooldown_seconds": cooldownSec,
			"retry_after":      cooldownSec,
			"data":             conn,
		})
	}
}

func dataSourceSyncAll(db *gorm.DB, dh *services.DataHubClient, tracker *syncCooldownTracker, afterHook func()) gin.HandlerFunc {
	return func(c *gin.Context) {
		startedAt := time.Now()
		const batchKey = "__all__"
		if tracker != nil {
			if rem, ok := tracker.tryStart(batchKey); !ok {
				c.Header("Retry-After", strconv.Itoa(rem))
				c.JSON(http.StatusTooManyRequests, gin.H{
					"success":          false,
					"message":          fmt.Sprintf("Sync All sedang dalam jeda anti-spam. Silakan tunggu %d detik lagi.", rem),
					"retry_after":      rem,
					"cooldown_seconds": int(tracker.window.Seconds()),
				})
				return
			}
		}

		res, err := dh.TriggerBatchIngest()
		if err != nil {
			if tracker != nil {
				tracker.finish(batchKey, false)
			}
			failLog := models.DataSourceActivityLog{
				ID:             uuid.New(),
				ConnectionName: "All Data Sources",
				Type:           "postgres",
				Event:          "Sync All Triggered (Data Hub Failed)",
				Status:         "FAILED",
				Records:        0,
				Duration:       fmt.Sprintf("%.1fs", time.Since(startedAt).Seconds()),
				Timestamp:      time.Now().Format("15:04:05"),
			}
			db.Create(&failLog)
			c.JSON(http.StatusBadGateway, gin.H{
				"success":      false,
				"message":      "Failed to trigger sync all: " + err.Error(),
				"dataHubError": err.Error(),
			})
			return
		}

		if tracker != nil {
			tracker.finish(batchKey, true)
		}
		if afterHook != nil {
			afterHook()
		}

		now := time.Now().UTC()
		var allConns []models.DataSourceConnection
		if err := db.Find(&allConns).Error; err == nil {
			for i := range allConns {
				sched := models.NormalizeSyncSchedule(allConns[i].SyncSchedule)
				nextSync := models.ComputeNextSyncAt(sched, now)
				_ = db.Model(&allConns[i]).Updates(map[string]interface{}{
					"sync_schedule":  sched,
					"last_sync":      "Just now",
					"last_synced_at": &now,
					"next_sync_at":   nextSync,
				}).Error
			}
		}

		sourcesCount := 0
		if sc, ok := res["sources_count"].(float64); ok {
			sourcesCount = int(sc)
		}

		logEntry := models.DataSourceActivityLog{
			ID:             uuid.New(),
			ConnectionName: fmt.Sprintf("All Data Sources (%d)", sourcesCount),
			Type:           "postgres",
			Event:          "Sync All Triggered",
			Status:         "SUCCESS",
			Records:        sourcesCount,
			Duration:       fmt.Sprintf("%.1fs", time.Since(startedAt).Seconds()),
			Timestamp:      time.Now().Format("15:04:05"),
		}
		db.Create(&logEntry)

		cooldownSec := int(dataSourceSyncCooldown.Seconds())
		if tracker != nil {
			cooldownSec = int(tracker.window.Seconds())
		}
		c.JSON(http.StatusOK, gin.H{
			"success":          true,
			"message":          "Full synchronization initiated for all registered data sources.",
			"job_id":           res["job_id"],
			"log_id":           logEntry.ID,
			"cooldown_seconds": cooldownSec,
			"retry_after":      cooldownSec,
			"data":             res,
		})
	}
}

func dataSourceSyncStatus(db *gorm.DB, dh *services.DataHubClient) gin.HandlerFunc {
	return func(c *gin.Context) {
		jobID := c.Param("jobId")
		status, err := dh.GetIngestStatus(jobID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": err.Error()})
			return
		}

		if st, _ := status["status"].(string); st == "completed" {
			var processed int
			if rp, ok := status["records_processed"].(float64); ok {
				processed = int(rp)
			}
			if logIDStr := c.Query("log_id"); logIDStr != "" {
				if logUUID, parseErr := uuid.Parse(logIDStr); parseErr == nil {
					var logRow models.DataSourceActivityLog
					if db.First(&logRow, "id = ?", logUUID).Error == nil {
						db.Model(&models.DataSourceActivityLog{}).Where("id = ?", logUUID).Updates(map[string]interface{}{
							"records": processed,
							"event":   "Manual Triggered Sync (Completed)",
						})
						if logRow.ConnectionID != uuid.Nil {
							now := time.Now().UTC()
							db.Model(&models.DataSourceConnection{}).Where("id = ?", logRow.ConnectionID).Updates(map[string]interface{}{
								"last_sync":      "Just now",
								"last_synced_at": &now,
							})
						}
					}
				}
			}
		} else if st == "failed" {
			errMsg, _ := status["error_message"].(string)
			if errMsg == "" {
				errMsg = "Background ingestion failed in Data Hub worker"
			}
			if logIDStr := c.Query("log_id"); logIDStr != "" {
				if logUUID, parseErr := uuid.Parse(logIDStr); parseErr == nil {
					var logRow models.DataSourceActivityLog
					if db.First(&logRow, "id = ?", logUUID).Error == nil {
						db.Model(&models.DataSourceActivityLog{}).Where("id = ?", logUUID).Updates(map[string]interface{}{
							"status": "FAILED",
							"event":  "Manual Triggered Sync (Failed)",
						})
						if logRow.ConnectionID != uuid.Nil {
							db.Model(&models.DataSourceConnection{}).Where("id = ?", logRow.ConnectionID).Updates(map[string]interface{}{
								"status":     "Error",
								"last_error": errMsg,
							})
						}
					}
				}
			}
		}

		c.JSON(http.StatusOK, gin.H{"success": true, "data": status})
	}
}

func dataSourceUpdateMappings(db *gorm.DB, dh *services.DataHubClient) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid ID format"})
			return
		}
		var conn models.DataSourceConnection
		if err := db.First(&conn, "id = ?", id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Data source connection not found"})
			return
		}

		type MappingPayload struct {
			DataMappings   []models.TableDataMapping `json:"dataMappings"`
			MaxRowsPerSync *int                      `json:"maxRowsPerSync,omitempty"`
		}
		var req MappingPayload
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}

		if req.MaxRowsPerSync != nil {
			conn.MaxRowsPerSync = models.NormalizeRowLimit(*req.MaxRowsPerSync)
		}
		conn.DataMappings = models.ApplyAutoMappingDefaults(req.DataMappings, conn.SyncSchedule)
		if err := db.Save(&conn).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to update mappings: " + err.Error()})
			return
		}

		hubErr := syncSourceToHubSSLStrict(db, dh, &conn)

		logEntry := models.DataSourceActivityLog{
			ID:             uuid.New(),
			ConnectionID:   conn.ID,
			ConnectionName: conn.Name,
			Type:           conn.Type,
			Event:          "Schema Mappings Updated",
			Status:         "SUCCESS",
			Records:        len(req.DataMappings),
			Duration:       "0.2s",
			Timestamp:      time.Now().Format("15:04:05"),
		}
		db.Create(&logEntry)

		c.JSON(http.StatusOK, gin.H{
			"success":           true,
			"message":           fmt.Sprintf("Successfully saved %d table data mappings for %s.", len(req.DataMappings), conn.Name),
			"data":              conn,
			"dataHubRegistered": hubErr == nil,
			"dataHubError":      errString(hubErr),
		})
	}
}

func dataSourceReconcile(db *gorm.DB, dh *services.DataHubClient) gin.HandlerFunc {
	return func(c *gin.Context) {
		startedAt := time.Now()
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid ID format"})
			return
		}
		var conn models.DataSourceConnection
		if err := db.First(&conn, "id = ?", id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Data source connection not found"})
			return
		}

		res, err := dh.ReconcileSource(id.String())
		if err != nil || res == nil {
			errMsg := "Data Hub returned empty response"
			if err != nil {
				errMsg = err.Error()
			}
			failLog := models.DataSourceActivityLog{
				ID:             uuid.New(),
				ConnectionID:   conn.ID,
				ConnectionName: conn.Name,
				Type:           conn.Type,
				Event:          "Deletion Reconcile Failed (Data Hub Unreachable)",
				Status:         "FAILED",
				Records:        0,
				Duration:       fmt.Sprintf("%.1fs", time.Since(startedAt).Seconds()),
				Timestamp:      time.Now().Format("15:04:05"),
			}
			db.Create(&failLog)
			c.JSON(http.StatusBadGateway, gin.H{
				"success":      false,
				"message":      "Deletion reconciliation failed: Data Hub unreachable (" + errMsg + ")",
				"dataHubError": errMsg,
			})
			return
		}

		totalDeletes := 0
		if td, ok := res["total_deletes_detected"].(float64); ok {
			totalDeletes = int(td)
		}
		logEntry := models.DataSourceActivityLog{
			ID:             uuid.New(),
			ConnectionID:   conn.ID,
			ConnectionName: conn.Name,
			Type:           conn.Type,
			Event:          "Deletion Reconcile Completed",
			Status:         "SUCCESS",
			Records:        totalDeletes,
			Duration:       fmt.Sprintf("%.1fs", time.Since(startedAt).Seconds()),
			Timestamp:      time.Now().Format("15:04:05"),
		}
		db.Create(&logEntry)

		c.JSON(http.StatusOK, res)
	}
}

func dataSourceMappedRecords(db *gorm.DB, dh *services.DataHubClient) gin.HandlerFunc {
	return func(c *gin.Context) {
		targetScope := c.Query("target_scope")
		targetModule := c.Query("target_module")
		sourceID := c.Query("source_id")

		norm := func(s string) string {
			s = strings.ToLower(strings.TrimSpace(s))
			s = strings.ReplaceAll(s, " ", "_")
			s = strings.ReplaceAll(s, "-", "_")
			return s
		}
		moduleMatch := func(savedModule, queryModule string) bool {
			if queryModule == "" {
				return true
			}
			s1 := norm(savedModule)
			s2 := norm(queryModule)
			if s1 == s2 || strings.Contains(s1, s2) || strings.Contains(s2, s1) {
				return true
			}
			if (strings.Contains(s1, "corporate_risk") || strings.Contains(s1, "risk_profile")) &&
				(strings.Contains(s2, "corporate_risk") || strings.Contains(s2, "risk_profile") || strings.Contains(s2, "risk_universe")) {
				return true
			}
			if (strings.Contains(s1, "anomaly") || strings.Contains(s1, "continuous")) &&
				(strings.Contains(s2, "anomaly") || strings.Contains(s2, "continuous") || strings.Contains(s2, "analytics")) {
				return true
			}
			if strings.Contains(s1, "analytics") && strings.Contains(s2, "analytics") {
				return true
			}
			if (strings.Contains(s1, "benford") && strings.Contains(s2, "benford")) ||
				(strings.Contains(s1, "duplicate") && strings.Contains(s2, "duplicate")) ||
				(strings.Contains(s1, "reconciliation") && strings.Contains(s2, "reconciliation")) ||
				((strings.Contains(s1, "scoring") || strings.Contains(s1, "entity")) && (strings.Contains(s2, "scoring") || strings.Contains(s2, "entity"))) {
				return true
			}
			return false
		}
		scopeMatch := func(savedScope, queryScope string) bool {
			if queryScope == "" || savedScope == "" {
				return true
			}
			n1 := norm(savedScope)
			n2 := norm(queryScope)
			if n1 == n2 {
				return true
			}
			// Internal Audit Performance (KPI) is listed under audit_features in Data Source settings
			if (n1 == "audit_features" && n2 == "reporting") || (n1 == "reporting" && n2 == "audit_features") {
				return true
			}
			return false
		}

		var connections []models.DataSourceConnection
		q := db.Order("updated_at DESC")
		if sourceID != "" && sourceID != "all" {
			if parsedID, err := uuid.Parse(sourceID); err == nil {
				q = q.Where("id = ?", parsedID)
			}
		}
		q.Find(&connections)

		type MappedResult struct {
			ConnectionID       string                     `json:"connection_id"`
			ConnectionName     string                     `json:"connection_name"`
			TableName          string                     `json:"table_name"`
			TargetScope        string                     `json:"target_scope"`
			TargetModule       string                     `json:"target_module"`
			AuditField         string                     `json:"audit_field"`
			RowLimit           int                        `json:"row_limit,omitempty"`
			EffectiveRowLimit  int                        `json:"effective_row_limit,omitempty"`
			SourceTotalRows    int64                      `json:"source_total_rows,omitempty"`
			PulledRows         int64                      `json:"pulled_rows,omitempty"`
			SyncedRows         int64                      `json:"synced_rows"`
			TotalRows          int64                      `json:"total_rows"`
			Profile            map[string]interface{}     `json:"profile,omitempty"`
			DataHubUnavailable bool                       `json:"data_hub_unavailable,omitempty"`
			SampleRecords      []map[string]interface{}   `json:"sample_records"`
			AnomalyRules       []string                   `json:"anomaly_rules,omitempty"`
			CustomRules        []models.CustomAnomalyRule `json:"custom_rules,omitempty"`
		}

		queryLimit := 0
		if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
			if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
				queryLimit = parsed
			}
		}

		results := make([]MappedResult, 0)
		for _, conn := range connections {
			for _, m := range conn.DataMappings {
				if !m.IsActive {
					continue
				}
				if targetScope != "" && !scopeMatch(m.TargetScope, targetScope) {
					continue
				}
				if targetModule != "" && !moduleMatch(m.TargetModule, targetModule) {
					continue
				}

				sampleRows := make([]map[string]interface{}, 0)
				var sourceTotalRows int64
				var pulledRows int64
				var syncedRows int64
				var totalRows int64
				var profile map[string]interface{}
				hubUnavailable := true

				effectiveRowLimit := models.NormalizeRowLimit(m.RowLimit)
				if effectiveRowLimit == 0 {
					effectiveRowLimit = models.NormalizeRowLimit(conn.MaxRowsPerSync)
				}
				previewLimit := 50
				if effectiveRowLimit > 0 {
					previewLimit = effectiveRowLimit
				}
				if queryLimit > 0 {
					if previewLimit == 0 || queryLimit < previewLimit {
						previewLimit = queryLimit
					}
				}
				if previewLimit > 2000 {
					previewLimit = 2000
				}

				if conn.Status != "Error" && dh != nil {
					if prevRes, prevErr := dh.PreviewSourceTableWithLimit(conn.ID.String(), m.TableName, previewLimit, effectiveRowLimit); prevErr == nil && prevRes != nil {
						hubUnavailable = false
						if dataObj, ok := prevRes["data"].(map[string]interface{}); ok {
							if rawRows, ok := dataObj["rows"].([]interface{}); ok {
								for _, item := range rawRows {
									if rowMap, ok := item.(map[string]interface{}); ok {
										sampleRows = append(sampleRows, rowMap)
									}
								}
							}
							if str, ok := dataObj["source_total_rows"].(float64); ok && str > 0 {
								sourceTotalRows = int64(str)
							}
							if pr, ok := dataObj["pulled_rows"].(float64); ok && pr > 0 {
								pulledRows = int64(pr)
							}
							if sr, ok := dataObj["synced_rows"].(float64); ok && sr > 0 {
								syncedRows = int64(sr)
							}
							if tr, ok := dataObj["total_rows"].(float64); ok && tr > 0 {
								totalRows = int64(tr)
							}
							if prof, ok := dataObj["profile"].(map[string]interface{}); ok {
								profile = prof
								if sourceTotalRows == 0 {
									if pstr, ok := prof["source_total_rows"].(float64); ok && pstr > 0 {
										sourceTotalRows = int64(pstr)
									}
								}
								if pulledRows == 0 {
									if ppr, ok := prof["pulled_rows"].(float64); ok && ppr > 0 {
										pulledRows = int64(ppr)
									}
								}
								if totalRows == 0 {
									if ptr, ok := prof["total_rows"].(float64); ok && ptr > 0 {
										totalRows = int64(ptr)
									}
								}
							}
						}
						if sourceTotalRows == 0 {
							sourceTotalRows = totalRows
						}
						if pulledRows == 0 {
							if effectiveRowLimit > 0 && sourceTotalRows > 0 && int64(effectiveRowLimit) < sourceTotalRows {
								pulledRows = int64(effectiveRowLimit)
							} else if totalRows > 0 {
								pulledRows = totalRows
							} else {
								pulledRows = int64(len(sampleRows))
							}
						}
						if totalRows == 0 {
							totalRows = pulledRows
						}
					}
				}

				results = append(results, MappedResult{
					ConnectionID:       conn.ID.String(),
					ConnectionName:     conn.Name,
					TableName:          m.TableName,
					TargetScope:        m.TargetScope,
					TargetModule:       m.TargetModule,
					AuditField:         m.AuditField,
					RowLimit:           models.NormalizeRowLimit(m.RowLimit),
					EffectiveRowLimit:  effectiveRowLimit,
					SourceTotalRows:    sourceTotalRows,
					PulledRows:         pulledRows,
					SyncedRows:         syncedRows,
					TotalRows:          totalRows,
					Profile:            profile,
					DataHubUnavailable: hubUnavailable,
					SampleRecords:      sampleRows,
					AnomalyRules:       m.AnomalyRules,
					CustomRules:        m.CustomRules,
				})
			}
		}

		c.JSON(http.StatusOK, gin.H{"success": true, "data": results})
	}
}

func defaultServerTierDefinitions() []map[string]interface{} {
	return []map[string]interface{}{
		{
			"profile":                        "starter",
			"tier_id":                        "starter",
			"tier_label":                     "Tier 1",
			"ram_spec":                       "≤ 4 GB RAM",
			"cpu_spec":                       "1–2 vCPU",
			"storage_spec":                   "40–80 GB SSD",
			"description":                    "Cocok untuk pengembangan lokal, pengujian awal, atau dataset skala kecil.",
			"chunk_size":                     10000,
			"max_parallel_tables":            1,
			"max_connections_per_source":     1,
			"sample_size_ai":                 50000,
			"recommended_max_rows_per_table": 5000,
			"safe_max_rows_per_table":        20000,
			"recommended_total_rows_per_sync": 25000,
			"safe_max_total_rows_per_sync":   50000,
			"recommended_preview_limit":      100,
			"max_preview_limit":              500,
		},
		{
			"profile":                        "demo",
			"tier_id":                        "demo",
			"tier_label":                     "Tier 2",
			"ram_spec":                       "8 GB RAM",
			"cpu_spec":                       "2–4 vCPU",
			"storage_spec":                   "100 GB NVMe SSD",
			"description":                    "Standar VPS demo/evaluasi dengan keseimbangan performa UI, Data Hub, dan AI.",
			"chunk_size":                     50000,
			"max_parallel_tables":            1,
			"max_connections_per_source":     2,
			"sample_size_ai":                 200000,
			"recommended_max_rows_per_table": 25000,
			"safe_max_rows_per_table":        100000,
			"recommended_total_rows_per_sync": 100000,
			"safe_max_total_rows_per_sync":   250000,
			"recommended_preview_limit":      250,
			"max_preview_limit":              1000,
		},
		{
			"profile":                        "standard",
			"tier_id":                        "standard",
			"tier_label":                     "Tier 3",
			"ram_spec":                       "16–32 GB RAM",
			"cpu_spec":                       "4–8 vCPU",
			"storage_spec":                   "250–500 GB NVMe SSD",
			"description":                    "Untuk lingkungan staging atau produksi skala menengah dengan multi-database.",
			"chunk_size":                     75000,
			"max_parallel_tables":            2,
			"max_connections_per_source":     3,
			"sample_size_ai":                 500000,
			"recommended_max_rows_per_table": 100000,
			"safe_max_rows_per_table":        500000,
			"recommended_total_rows_per_sync": 500000,
			"safe_max_total_rows_per_sync":   1500000,
			"recommended_preview_limit":      500,
			"max_preview_limit":              2500,
		},
		{
			"profile":                        "prod",
			"tier_id":                        "prod",
			"tier_label":                     "Tier 4",
			"ram_spec":                       "64–128 GB RAM",
			"cpu_spec":                       "16–32 vCPU",
			"storage_spec":                   "1–2 TB Enterprise NVMe",
			"description":                    "Server produksi klien skala besar (1 TB+, 50+ pengguna bersamaan, multi-database).",
			"chunk_size":                     100000,
			"max_parallel_tables":            3,
			"max_connections_per_source":     4,
			"sample_size_ai":                 1000000,
			"recommended_max_rows_per_table": 500000,
			"safe_max_rows_per_table":        2000000,
			"recommended_total_rows_per_sync": 2000000,
			"safe_max_total_rows_per_sync":   5000000,
			"recommended_preview_limit":      1000,
			"max_preview_limit":              5000,
		},
	}
}

func dataSourceServerCapacity(dh *services.DataHubClient) gin.HandlerFunc {
	return func(c *gin.Context) {
		if dh != nil {
			if res, err := dh.GetPipelineCapacity(); err == nil && res != nil {
				var dataMap map[string]interface{}
				if wrapped, ok := res["data"].(map[string]interface{}); ok && wrapped != nil {
					dataMap = wrapped
				} else if _, hasTier := res["active_tier"]; hasTier {
					dataMap = res
				}
				if dataMap != nil {
					enriched := make(map[string]interface{}, len(dataMap)+2)
					for k, v := range dataMap {
						enriched[k] = v
					}
					enriched["source"] = "data_hub"
					enriched["data_hub_available"] = true
					c.JSON(http.StatusOK, gin.H{
						"success":          true,
						"source":           "data_hub",
						"dataHubAvailable": true,
						"data":             enriched,
					})
					return
				}
			}
		}

		tiers := defaultServerTierDefinitions()
		envTier := strings.ToLower(strings.TrimSpace(os.Getenv("HARDWARE_PROFILE")))
		if envTier == "" {
			envTier = strings.ToLower(strings.TrimSpace(os.Getenv("SERVER_TIER")))
		}
		active := tiers[1] // default demo tier
		for _, t := range tiers {
			if t["tier_id"] == envTier {
				active = t
				break
			}
		}
		c.JSON(http.StatusOK, gin.H{
			"success":          true,
			"source":           "fallback",
			"dataHubAvailable": false,
			"data": gin.H{
				"active_tier":        active,
				"tiers":              tiers,
				"source":             "fallback",
				"data_hub_available": false,
			},
		})
	}
}
