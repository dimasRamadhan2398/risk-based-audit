package annualplan

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"audit-service/controllers/crud"
	"audit-service/models"
	apperrors "audit-service/pkg/errors"
	"audit-service/pkg/logger"
	"audit-service/pkg/masterclient"
	form "audit-service/services/activity_plan_form"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Error codes of the PKAT region check (docs/region-master-plan.md section 4).
const (
	// ErrCodeRegionNotFound: a regionIds entry is not an existing, active
	// master-service region (422).
	ErrCodeRegionNotFound = "PKAT_REGION_NOT_FOUND"
	// ErrCodeRegionMasterUnavailable: master-service could not be asked
	// (unreachable, timeout, 5xx, token refused), so a new region could not be
	// checked (503). The save is refused rather than storing an unchecked id.
	ErrCodeRegionMasterUnavailable = "PKAT_REGION_MASTER_UNAVAILABLE"
)

// regionCallTimeout bounds one region lookup.
const regionCallTimeout = 3 * time.Second

// RegionGetter reads one master-service region with the caller's
// Authorization header (*masterclient.MasterClient).
type RegionGetter interface {
	GetRegion(ctx context.Context, authorization, id string) (*masterclient.Region, error)
}

// defaultRegions is the region source of PrepareOnCreate and PrepareOnUpdate:
// this stack's master-service.
func defaultRegions() RegionGetter { return masterclient.GetClient() }

// regionErrorDetails is error.details (JSON) of the region errors. Row is
// 1-based.
type regionErrorDetails struct {
	Field    string `json:"field"`
	Row      int    `json:"row"`
	RegionID string `json:"regionId,omitempty"`
}

func regionError(code string, status, row int, regionID, message string) *apperrors.AppError {
	e := apperrors.New(code, message, status)
	if b, err := json.Marshal(regionErrorDetails{Field: "regionIds", Row: row, RegionID: regionID}); err == nil {
		e.Details = string(b)
	}
	return e
}

// resolveRegions de-duplicates each row's regionIds and writes regionNames
// from master-service in the same order; client-sent regionNames are
// discarded. prior is the stored plan's rows (nil on create).
//
// A region the same row (by row id) already holds with a stored name keeps
// that name and is not looked up again, so re-saving a row never fails
// because one of its regions was since deactivated or master-service is
// down, and a row whose regionIds did not change needs no call at all. Every
// other id must be an existing, active region: 422 PKAT_REGION_NOT_FOUND
// otherwise, 503 PKAT_REGION_MASTER_UNAVAILABLE when master-service cannot be
// asked. Each distinct id is looked up at most once per save.
//
// The lookups forward the caller's Authorization header, which crud puts in
// the transaction context (crud.Authorization).
func resolveRegions(tx *gorm.DB, regions RegionGetter, rows, prior []models.AnnualAuditActivity) error {
	held := make(map[string]map[string]string, len(prior))
	for _, p := range prior {
		if len(p.RegionIDs) == 0 || len(p.RegionIDs) != len(p.RegionNames) {
			continue
		}
		names := make(map[string]string, len(p.RegionIDs))
		for j, id := range p.RegionIDs {
			if key, ok := regionKey(id); ok {
				names[key] = p.RegionNames[j]
			}
		}
		held[form.RowKey(p.ID)] = names
	}

	ctx := context.Background()
	if tx != nil && tx.Statement != nil && tx.Statement.Context != nil {
		ctx = tx.Statement.Context
	}
	authorization := crud.Authorization(ctx)
	looked := map[string]*masterclient.Region{}

	for i := range rows {
		ids, err := dedupeRegionIDs(rows[i].RegionIDs, i+1)
		if err != nil {
			return err
		}
		names := make([]string, len(ids))
		kept := held[form.RowKey(rows[i].ID)]
		for j, id := range ids {
			if name, ok := kept[id]; ok {
				names[j] = name
				continue
			}
			r, ok := looked[id]
			if !ok {
				r, err = lookupRegion(ctx, regions, authorization, id, i+1)
				if err != nil {
					return err
				}
				looked[id] = r
			}
			if !r.IsActive {
				return regionError(ErrCodeRegionNotFound, http.StatusUnprocessableEntity, i+1, id,
					fmt.Sprintf("activity %d: region %s is not active", i+1, id))
			}
			names[j] = regionDisplayName(r)
		}
		rows[i].RegionIDs, rows[i].RegionNames = ids, names
	}
	return nil
}

// regionKeySent reports, per row of the activities body, whether the row has a
// regionIds key (any value, null included). When the body cannot be read as
// a list of objects every row counts as sent.
func regionKeySent(body []byte, n int) []bool {
	sent := make([]bool, n)
	var raw []map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil || len(raw) != n {
		for i := range sent {
			sent[i] = true
		}
		return sent
	}
	for i, m := range raw {
		_, sent[i] = m["regionIds"]
	}
	return sent
}

// keepOmittedRegions gives a row that was sent without regionIds the stored
// regionIds and regionNames of the same row (by row id), so a client that
// does not know the field (an older form, a status-only save that rebuilds
// the rows) does not clear them. To clear a row's regions a client sends
// "regionIds": [].
func keepOmittedRegions(rows []models.AnnualAuditActivity, sent []bool, prior []models.AnnualAuditActivity) {
	byID := make(map[string]models.AnnualAuditActivity, len(prior))
	for _, p := range prior {
		byID[form.RowKey(p.ID)] = p
	}
	for i := range rows {
		if i < len(sent) && sent[i] {
			continue
		}
		p, ok := byID[form.RowKey(rows[i].ID)]
		if !ok {
			continue
		}
		rows[i].RegionIDs = append([]string(nil), p.RegionIDs...)
		rows[i].RegionNames = append([]string(nil), p.RegionNames...)
	}
}

// lookupRegion reads one region. A region master-service does not know is
// 422; any other failure is 503.
func lookupRegion(ctx context.Context, regions RegionGetter, authorization, id string, row int) (*masterclient.Region, error) {
	if regions == nil {
		return nil, regionError(ErrCodeRegionMasterUnavailable, http.StatusServiceUnavailable, row, id,
			"Region master data is unavailable; try again shortly")
	}
	callCtx, cancel := context.WithTimeout(ctx, regionCallTimeout)
	defer cancel()
	r, err := regions.GetRegion(callCtx, authorization, id)
	switch {
	case err == nil && r != nil:
		return r, nil
	case err == nil || masterclient.IsNotFound(err):
		return nil, regionError(ErrCodeRegionNotFound, http.StatusUnprocessableEntity, row, id,
			fmt.Sprintf("activity %d: region %s is not a region in the master data", row, id))
	default:
		logger.Warn("annual plan: region lookup failed",
			logger.LogField("region_id", id), logger.LogField("error", err.Error()))
		return nil, regionError(ErrCodeRegionMasterUnavailable, http.StatusServiceUnavailable, row, id,
			"Region master data is unavailable; try again shortly")
	}
}

// dedupeRegionIDs trims ids, drops empty entries and repeats (first one
// wins) and returns them as lower-case UUIDs. An id that is not a UUID cannot
// be a region: 422 PKAT_REGION_NOT_FOUND. The result is never nil.
func dedupeRegionIDs(ids []string, row int) ([]string, error) {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		key, ok := regionKey(raw)
		if !ok {
			return nil, regionError(ErrCodeRegionNotFound, http.StatusUnprocessableEntity, row, strings.TrimSpace(raw),
				fmt.Sprintf("activity %d: region %q is not a region in the master data", row, strings.TrimSpace(raw)))
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out, nil
}

// regionKey is the canonical form of a region id (a lower-case, non-zero UUID).
func regionKey(id string) (string, bool) {
	u, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil || u == uuid.Nil {
		return "", false
	}
	return u.String(), true
}

// regionDisplayName is the snapshot text of a region: its name, else its code.
func regionDisplayName(r *masterclient.Region) string {
	if n := strings.TrimSpace(r.Name); n != "" {
		return n
	}
	return strings.TrimSpace(r.Code)
}
