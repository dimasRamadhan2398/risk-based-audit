package activityplanform_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"audit-service/models"
	"audit-service/pkg/activitycode/sqlitetest"
	form "audit-service/services/activity_plan_form"
)

const (
	rkaRegionA = "0b6f1c1e-2a3b-4c5d-8e9f-111111111111"
	rkaRegionB = "0b6f1c1e-2a3b-4c5d-8e9f-222222222222"
	rkaRowWith = "5d1a8f00-0000-4000-8000-00000000000a"
	rkaRowNone = "5d1a8f00-0000-4000-8000-00000000000b"
	rkaRowGone = "5d1a8f00-0000-4000-8000-00000000000c"
)

// The RKA view shows each row's live PKAT regions (ids and names, PKAT order),
// [] for a PKAT row without regions (including rows stored before regions
// existed, which have no regionIds key), and [] for a row whose PKAT row is
// gone (snapshot source: regions are not copied to the RKA row).
func TestRKAViewExposesLivePKATRegions(t *testing.T) {
	db := sqlitetest.Open(t, &models.AuditAnnual{}, &models.ActivityPlan{}, &models.AuditActivity{}, &models.AuditExecution{})

	pkat := models.AuditAnnual{
		Year: 2026, Title: "PKAT 2026", Code: "PKAT-2026-001",
		Activities: []models.AnnualAuditActivity{
			{ID: rkaRowWith, Name: "Audit Cabang", Category: models.ActivityTypeAssurance,
				RegionIDs: []string{rkaRegionB, rkaRegionA}, RegionNames: []string{"Region Makassar", "Region Surabaya"}},
			{ID: rkaRowNone, Name: "Audit TI", Category: models.ActivityTypeAssurance},
		},
	}
	if err := db.Create(&pkat).Error; err != nil {
		t.Fatal(err)
	}
	// A legacy stored row: no regionIds / regionNames keys at all.
	var stored []map[string]interface{}
	raw, _ := json.Marshal(pkat.Activities)
	_ = json.Unmarshal(raw, &stored)
	delete(stored[1], "regionIds")
	delete(stored[1], "regionNames")
	legacy, _ := json.Marshal(stored)
	if err := db.Exec("UPDATE audit_annuals SET activities = ? WHERE id = ?", string(legacy), pkat.ID).Error; err != nil {
		t.Fatal(err)
	}

	plan := models.ActivityPlan{
		FormVersion: models.ActivityPlanFormRKA, AnnualPlanID: &pkat.ID, PlanYear: "2026",
		PlanTitle: "RKA Assurance 2026", ActivityType: models.ActivityTypeAssurance, Status: "Draft",
	}
	if err := db.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	for i, annualID := range []string{rkaRowWith, rkaRowNone, rkaRowGone} {
		annualID := annualID
		row := models.AuditActivity{
			AnnualPlanID: pkat.ID, ActivityPlanID: &plan.ID, AnnualActivityID: &annualID,
			ProjectCode: "ASR-2026-00" + string(rune('1'+i)), Title: "Snapshot " + annualID[len(annualID)-1:],
			SortOrder: i, Status: "PLANNED",
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	d, err := form.Get(db, plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Rows) != 3 {
		t.Fatalf("want 3 rows, got %d", len(d.Rows))
	}
	want := []struct {
		source     string
		ids, names []string
	}{
		{"pkat", []string{rkaRegionB, rkaRegionA}, []string{"Region Makassar", "Region Surabaya"}},
		{"pkat", []string{}, []string{}},
		{"snapshot", []string{}, []string{}},
	}
	for i, w := range want {
		r := d.Rows[i]
		if r.Source != w.source || !reflect.DeepEqual(r.RegionIDs, w.ids) || !reflect.DeepEqual(r.RegionNames, w.names) {
			t.Errorf("row %d: source=%s regionIds=%v regionNames=%v, want %s %v %v",
				i+1, r.Source, r.RegionIDs, r.RegionNames, w.source, w.ids, w.names)
		}
	}

	// JSON keys and [] (not null) for rows without regions.
	body, _ := json.Marshal(d)
	if !strings.Contains(string(body), `"regionIds":["`+rkaRegionB+`","`+rkaRegionA+`"]`) ||
		!strings.Contains(string(body), `"regionNames":["Region Makassar","Region Surabaya"]`) {
		t.Errorf("detail JSON lacks the row regions: %s", body)
	}
	if strings.Contains(string(body), `"regionIds":null`) || strings.Contains(string(body), `"regionNames":null`) {
		t.Errorf("detail JSON has null regions: %s", body)
	}

	// The PKAT row picker shows the same live values.
	opts, err := form.Options(db, pkat.ID, models.ActivityTypeAssurance, &plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(opts) != 2 {
		t.Fatalf("want 2 options, got %d", len(opts))
	}
	if !reflect.DeepEqual(opts[0].RegionIDs, []string{rkaRegionB, rkaRegionA}) ||
		!reflect.DeepEqual(opts[0].RegionNames, []string{"Region Makassar", "Region Surabaya"}) {
		t.Errorf("option 1 regions: %v %v", opts[0].RegionIDs, opts[0].RegionNames)
	}
	if opts[1].RegionIDs == nil || len(opts[1].RegionIDs) != 0 || opts[1].RegionNames == nil || len(opts[1].RegionNames) != 0 {
		t.Errorf("option 2 regions: %#v %#v, want empty non-nil", opts[1].RegionIDs, opts[1].RegionNames)
	}
}
