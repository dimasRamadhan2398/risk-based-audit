package controllers

import (
	"time"

	"risk-service/models"
	"risk-service/pkg/kafka"
	"risk-service/services"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func loadFactorWeights(tx *gorm.DB) (map[uuid.UUID]float64, error) {
	return services.LoadFactorWeights(tx)
}

func rescoreYearRow(tx *gorm.DB, row *models.AuditUniverseYear, scores []models.AuditUniverseRiskScore, weights map[uuid.UUID]float64, now time.Time) (bool, error) {
	return services.RescoreYearRow(tx, row, scores, weights, now)
}

func saveYearRowScore(tx *gorm.DB, row *models.AuditUniverseYear) error {
	return services.SaveYearRowScore(tx, row)
}

func yearRowsScoredOn(tx *gorm.DB, corporateFactorIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	return services.YearRowsScoredOn(tx, corporateFactorIDs)
}

func recomputeScoredYears(tx *gorm.DB, now time.Time, lostScores map[uuid.UUID]bool) ([]models.AuditUniverseYear, error) {
	return services.RecomputeScoredYears(tx, now, lostScores)
}

func publishYearScores(events *kafka.Publisher, rows []models.AuditUniverseYear) {
	services.PublishYearScores(events, rows)
}
