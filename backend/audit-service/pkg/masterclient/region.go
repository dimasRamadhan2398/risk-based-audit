package masterclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Region is the part of GET /api/v1/regions/:id that audit-service uses
// (docs/region-master-plan.md section 2.1). Head and branches are not read:
// the frontend takes them from master-service directly.
type Region struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Scope    string `json:"scope"`
	IsActive bool   `json:"is_active"`
}

// GetRegion fetches one region with the caller's token. Not cached: a PKAT
// save must see whether the region is still active. ErrNotFound when
// master-service answers without a usable region; a 404 answer is an error
// that IsNotFound recognises.
func (c *MasterClient) GetRegion(ctx context.Context, authorization, id string) (*Region, error) {
	data, err := c.getData(ctx, authorization, "/api/v1/regions/"+url.PathEscape(strings.TrimSpace(id)), nil)
	if err != nil {
		return nil, err
	}
	var r Region
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("decode region: %w", err)
	}
	if strings.TrimSpace(r.ID) == "" {
		return nil, ErrNotFound
	}
	return &r, nil
}

// IsNotFound reports whether err from a lookup means master-service does not
// know the id: ErrNotFound, or a 404 answer (getData reports it as text).
func IsNotFound(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, ErrNotFound) || strings.Contains(err.Error(), "answered 404")
}
