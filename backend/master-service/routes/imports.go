package routes

import (
	"context"
	"fmt"
	"net/http"

	"master-service/pkg/authclient"
	"master-service/pkg/importer"
	"master-service/pkg/middleware"
	uploadguard "master-service/pkg/upload"
	"master-service/services"
	masterimports "master-service/services/imports"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func registerImportRoutes(api *gin.RouterGroup, db *gorm.DB, svc services.IServiceRegistry) {
	grp := api.Group("/master-imports")
	grp.Use(middleware.RequireAnyRoleOnWrites(importWriters...))

	importer.Mount(grp, importer.Config{
		Registry: masterimports.NewRegistry(db, svc),
		Store:    importer.NewGormStore(db),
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
			return authclient.WithAuthorization(ctx, c.GetHeader("Authorization"))
		},
		Scan: func(ctx context.Context, fileName string, content []byte) error {
			if _, uerr := uploadguard.Validate(ctx, fileName, content); uerr != nil {
				if uerr.Status == http.StatusServiceUnavailable {
					return fmt.Errorf("%w: %v", importer.ErrScanUnavailable, uerr)
				}
				return uerr
			}
			return nil
		},
	})
}
