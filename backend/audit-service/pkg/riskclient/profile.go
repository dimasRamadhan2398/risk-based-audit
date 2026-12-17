package riskclient

import (
	"context"
	"encoding/json"
	"fmt"
)

// Risk is one Corporate Risk Profile item (risk-service
// services.RiskResponse).
type Risk struct {
	Name        string           `json:"name"`
	Branch      *string          `json:"branch"`
	Assessments []RiskAssessment `json:"assessments"`
}

// RiskAssessment is how a risk was scored in one year, per quarter. Name and
// Branch are that year's wording and location.
type RiskAssessment struct {
	Year         int     `json:"year"`
	Name         string  `json:"name"`
	Branch       *string `json:"branch"`
	ImpactQ1     int     `json:"impact_q1"`
	ImpactQ2     int     `json:"impact_q2"`
	ImpactQ3     int     `json:"impact_q3"`
	ImpactQ4     int     `json:"impact_q4"`
	LikelihoodQ1 int     `json:"likelihood_q1"`
	LikelihoodQ2 int     `json:"likelihood_q2"`
	LikelihoodQ3 int     `json:"likelihood_q3"`
	LikelihoodQ4 int     `json:"likelihood_q4"`
}

// ListRisks returns the Corporate Risk Profile (GET /api/v1/risks).
func (c *RiskClient) ListRisks(ctx context.Context, authorization string) ([]Risk, error) {
	data, err := c.getData(ctx, authorization, "/api/v1/risks")
	if err != nil {
		return nil, err
	}
	var risks []Risk
	if err := json.Unmarshal(data, &risks); err != nil {
		return nil, fmt.Errorf("decode risk profile: %w", err)
	}
	return risks, nil
}
