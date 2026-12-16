package routes

import (
	"context"
	"fmt"

	"risk-service/middleware"
	"risk-service/pkg/avscan"
	"risk-service/pkg/importer"
	"risk-service/pkg/masterclient"
	riskimports "risk-service/services/imports"

	"github.com/gin-gonic/gin"
)

func registerImportRoutes(api *gin.RouterGroup, deps riskimports.Deps) {
	grp := api.Group("/risk-imports")
	// Import Center & Excel Data Import: only ADMIN and AUDITOR may read
	// modules/templates/jobs or upload/commit imports. VIEWER and other roles
	// are refused on every method.
	grp.Use(middleware.RequireAnyRole(importWriters...))

	var store importer.JobStore
	if deps.DB != nil {
		store = importer.NewGormStore(deps.DB)
	}

	importer.Mount(grp, importer.Config{
		Registry: riskimports.NewRegistry(deps),
		Store:    store,
		Limits:   importer.DefaultLimits(),
		Roles: func(c *gin.Context) []string {
			v, _ := c.Get("roles")
			roles, _ := v.([]string)
			return roles
		},
		UserID: func(c *gin.Context) string {
			v, _ := c.Get("user_id")
			id, _ := v.(string)
			return id
		},
		EnrichContext: func(ctx context.Context, c *gin.Context) context.Context {
			return masterclient.WithAuthorization(ctx, c.GetHeader("Authorization"))
		},
		Scan: func(ctx context.Context, fileName string, content []byte) error {
			if err := avscan.Default().CheckBytes(ctx, fileName, content); err != nil {
				if avscan.IsInfected(err) {
					return err
				}
				return fmt.Errorf("%w: %v", importer.ErrScanUnavailable, err)
			}
			return nil
		},
	})
}
