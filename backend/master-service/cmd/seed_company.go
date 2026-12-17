package main

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"master-service/models"
	"master-service/pkg/companylogo"
	"master-service/pkg/database"
	"master-service/pkg/logger"

	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

// tenantCompanyCode marks the company created at onboarding. The admin may
// rename it; the code is how a re-run recognises it.
const tenantCompanyCode = "CMP-001"

var (
	seedCompanyName      string
	seedCompanyType      string
	seedCompanyLogoStdin bool
)

// seedCompanyCmd creates the client's own company in a new tenant
// (onboard-tenant.sh step 4, from the Site Generator). Screens such as Vision,
// Mission & Goals cannot save without a company. It never runs DDL:
// `master migrate` must have run first.
var seedCompanyCmd = &cobra.Command{
	Use:   "seed-company",
	Short: "Create the tenant's own company (idempotent)",
	Long: `Create the tenant's own company. Nothing changes when the onboarding company
(code CMP-001, even if renamed or deleted) or a company with the same name
already exists. Requires a prior "master migrate".

With --logo-stdin the company logo (PNG or JPEG bytes) is read from stdin and
stored on the company. If the company already exists without a logo, the logo
is added to it.`,
	RunE: runSeedCompany,
}

func init() {
	seedCompanyCmd.Flags().StringVar(&seedCompanyName, "name", "", "company name, 2-150 characters")
	seedCompanyCmd.Flags().StringVar(&seedCompanyType, "type", "holding", "holding | subsidiary | branch")
	seedCompanyCmd.Flags().BoolVar(&seedCompanyLogoStdin, "logo-stdin", false, "read the company logo (PNG or JPEG, max 512 KiB) from stdin")
	_ = seedCompanyCmd.MarkFlagRequired("name")
	rootCmd.AddCommand(seedCompanyCmd)
}

func parseCompanyInput(name, companyType string) (string, models.CompanyType, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 2 || n > 150 {
		return "", "", fmt.Errorf("company name must be 2-150 characters")
	}
	t := models.CompanyType(strings.ToUpper(strings.TrimSpace(companyType)))
	switch t {
	case models.CompanyTypeHolding, models.CompanyTypeSubsidiary, models.CompanyTypeBranch:
		return name, t, nil
	}
	return "", "", fmt.Errorf("company type must be holding, subsidiary or branch (got %q)", companyType)
}

func runSeedCompany(cmd *cobra.Command, args []string) error {
	// Validate the input before loading config or touching the database.
	if _, _, err := parseCompanyInput(seedCompanyName, seedCompanyType); err != nil {
		return err
	}
	var logoMime string
	var logo []byte
	if seedCompanyLogoStdin {
		raw, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), companylogo.MaxBytes+1))
		if err != nil {
			return fmt.Errorf("read logo from stdin: %w", err)
		}
		if logoMime, err = companylogo.Validate(raw); err != nil {
			return err
		}
		logo = raw
	}
	if err := initConfig(); err != nil {
		return err
	}
	if err := initLogger(); err != nil {
		return err
	}
	defer logger.Sync()

	db, err := database.NewPostgresConnection(&cfg.Database)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	return seedCompany(db, seedCompanyName, seedCompanyType, logoMime, logo, cmd.OutOrStdout())
}

// seedCompany is the database part of seed-company, separate for tests.
// logo may be nil (no logo).
func seedCompany(db *gorm.DB, name, companyType, logoMime string, logo []byte, out io.Writer) error {
	name, t, err := parseCompanyInput(name, companyType)
	if err != nil {
		return err
	}
	if !db.Migrator().HasTable(&models.Company{}) {
		return fmt.Errorf("table companies does not exist: run `master migrate` first")
	}

	// Unscoped: a deleted onboarding company still holds its unique code.
	var existing int64
	if err := db.Unscoped().Model(&models.Company{}).
		Where("company_code = ? OR LOWER(company_name) = LOWER(?)", tenantCompanyCode, name).
		Count(&existing).Error; err != nil {
		return fmt.Errorf("check existing company: %w", err)
	}
	if existing > 0 {
		// A retry of the same onboarding may bring the logo the first run lacked
		if len(logo) > 0 {
			res := db.Model(&models.Company{}).
				Where("company_code = ? AND (logo_data IS NULL OR octet_length(logo_data) = 0)", tenantCompanyCode).
				Updates(map[string]any{"logo_data": logo, "logo_mime": logoMime})
			if res.Error != nil {
				return fmt.Errorf("set company logo: %w", res.Error)
			}
			if res.RowsAffected > 0 {
				fmt.Fprintln(out, "Company already present, logo added")
				return nil
			}
		}
		fmt.Fprintln(out, "Company already present, nothing changed")
		return nil
	}

	company := models.Company{
		CompanyCode: tenantCompanyCode,
		CompanyName: name,
		LegalName:   name,
		CompanyType: t,
		IsActive:    true,
		LogoData:    logo,
		LogoMime:    logoMime,
	}
	// tax_id stays NULL: its unique index would treat "" as a value.
	if err := db.Omit("TaxID").Create(&company).Error; err != nil {
		return fmt.Errorf("create company: %w", err)
	}
	fmt.Fprintf(out, "Created company %q (%s)\n", name, t)
	return nil
}
