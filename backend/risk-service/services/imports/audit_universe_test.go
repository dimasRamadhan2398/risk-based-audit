package imports

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"risk-service/models"
	"risk-service/pkg/importer"
	"risk-service/pkg/kafka"
	"risk-service/pkg/masterclient"
	"risk-service/pkg/sqlitetest"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

func seedStandardUniverseForTest(t *testing.T, db *gorm.DB) {
	t.Helper()
	cgRootID := uuid.New()
	finRootID := uuid.New()
	rows := []models.StandardAuditUniverse{
		{ID: cgRootID, Name: "Corporate Governance", Category: "Corporate Governance"},
		{ID: uuid.New(), Name: "Corporate Governance", ParentID: &cgRootID, Category: "Corporate Governance"},
		{ID: finRootID, Name: "Finance", Category: "Finance"},
		{ID: uuid.New(), Name: "Accounts Payable", ParentID: &finRootID, Category: "Finance"},
		{ID: uuid.New(), Name: "Treasury", ParentID: &finRootID, Category: "Finance"},
	}
	for _, r := range rows {
		if err := db.Create(&r).Error; err != nil {
			t.Fatalf("seed standard_audit_universe %s: %v", r.Name, err)
		}
	}
}

func setupAuditUniverseTest(t *testing.T, deptSrc masterclient.DepartmentLister) (*gorm.DB, *importer.Schema) {
	t.Helper()
	db := sqlitetest.Open(t,
		&models.StandardAuditUniverse{},
		&models.CorporateAuditUniverse{},
		&models.AuditUniverseYear{},
		&models.KafkaOutboxEvent{},
		&importer.Job{},
		&importer.MappingProfile{},
	)
	seedStandardUniverseForTest(t, db)
	pub := kafka.NewPublisher(db, "risk-service-test")
	reg := NewRegistry(Deps{
		DB:             db,
		Departments:    deptSrc,
		UniverseEvents: pub,
	})
	s, ok := reg.Get("risk.audit_universe")
	if !ok {
		t.Fatal("risk.audit_universe not registered")
	}
	return db, s
}

func auHeaders() []any {
	return []any{"Nama Entitas Audit", "Entitas Induk", "Referensi Standard Universe", "Departemen"}
}

func TestAuditUniverse_TemplateStructureAndDropdowns(t *testing.T) {
	db, s := setupAuditUniverseTest(t, fakeDepartments{depts: []masterclient.Department{deptFin, deptIT}})
	// Seed an existing root corporate node so SheetLists includes it.
	if err := db.Create(&models.CorporateAuditUniverse{ID: uuid.New(), Name: "Existing Root Ops"}).Error; err != nil {
		t.Fatal(err)
	}

	b, err := importer.BuildTemplate(context.Background(), s, importer.DefaultLimits())
	if err != nil {
		t.Fatalf("BuildTemplate: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	defer f.Close()

	rows, err := f.GetRows(importer.SheetData)
	if err != nil || len(rows) == 0 {
		t.Fatalf("Data sheet err=%v len=%d", err, len(rows))
	}
	if len(rows[0]) != 4 {
		t.Fatalf("col count = %d, want 4: %v", len(rows[0]), rows[0])
	}

	listRows, err := f.GetRows(importer.SheetLists)
	if err != nil {
		t.Fatalf("SheetLists err=%v", err)
	}
	found := map[string]bool{}
	for _, r := range listRows {
		for _, cell := range r {
			found[cell] = true
		}
	}
	for _, want := range []string{"Existing Root Ops", "Accounts Payable", "Corporate Governance", "Finance", "IT Operations"} {
		if !found[want] {
			t.Errorf("expected %q in SheetLists", want)
		}
	}
}

func TestAuditUniverse_IntraFileHierarchyUpsertUnchangedAndEvents(t *testing.T) {
	db, s := setupAuditUniverseTest(t, fakeDepartments{depts: []masterclient.Department{deptFin, deptIT}})
	ctx := context.Background()

	wb := buildCRPWorkbook(t, "", [][]any{
		auHeaders(),
		{"Finance", nil, "Finance", "DEPT-FIN"},
		{"Accounts Payable", "Finance", "Accounts Payable", "Finance"},
		{"Corporate Governance", nil, "Corporate Governance", nil},
		{"Board Oversight", "Corporate Governance", "Corporate Governance", nil},
	})
	parsed, ferr := importer.ReadWorkbook(wb, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}

	dryRep, err := importer.Run(ctx, s, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("DryRun: %v", err)
	}
	if dryRep.Create != 4 || dryRep.Invalid != 0 {
		t.Fatalf("DryRun = %+v, want create=4 invalid=0", dryRep)
	}

	commitRep, err := importer.Run(ctx, s, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if commitRep.Create != 4 || commitRep.Invalid != 0 {
		t.Fatalf("Commit = %+v, want create=4 invalid=0", commitRep)
	}

	var finNode, apNode, cgRoot, boardSub models.CorporateAuditUniverse
	if err := db.First(&finNode, "parent_id IS NULL AND name = ?", "Finance").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&apNode, "parent_id = ? AND name = ?", finNode.ID, "Accounts Payable").Error; err != nil {
		t.Fatal(err)
	}
	if apNode.DepartmentID == nil || *apNode.DepartmentID != deptFin.ID || apNode.StandardAuditUniverseID == nil {
		t.Fatalf("apNode links = %+v", apNode)
	}
	if err := db.First(&cgRoot, "parent_id IS NULL AND name = ?", "Corporate Governance").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&boardSub, "parent_id = ? AND name = ?", cgRoot.ID, "Board Oversight").Error; err != nil {
		t.Fatal(err)
	}

	// Verify StandardAuditUniverse disambiguation: cgRoot points to root, boardSub points to child.
	var cgStdRoot, cgStdChild models.StandardAuditUniverse
	if err := db.First(&cgStdRoot, "id = ?", *cgRoot.StandardAuditUniverseID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&cgStdChild, "id = ?", *boardSub.StandardAuditUniverseID).Error; err != nil {
		t.Fatal(err)
	}
	if cgStdRoot.ParentID != nil || cgStdChild.ParentID == nil {
		t.Fatalf("standard disambiguation failed: root.ParentID=%v child.ParentID=%v", cgStdRoot.ParentID, cgStdChild.ParentID)
	}

	var outboxCreated int64
	db.Model(&models.KafkaOutboxEvent{}).Where("event_type = ?", kafka.EventEntityCreated).Count(&outboxCreated)
	if outboxCreated != 4 {
		t.Fatalf("outbox entity.created = %d, want 4", outboxCreated)
	}

	// Re-import with blank optional standard_universe and department -> Unchanged == 4, no new outbox events.
	wbSame := buildCRPWorkbook(t, "", [][]any{
		auHeaders(),
		{"finance", nil, nil, nil},
		{"accounts payable", "finance", nil, nil},
		{"Corporate Governance", nil, nil, nil},
		{"Board Oversight", "Corporate Governance", nil, nil},
	})
	pSame, _ := importer.ReadWorkbook(wbSame, s, importer.DefaultLimits())
	repSame, err := importer.Run(ctx, s, pSame, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Re-import Run: %v", err)
	}
	if repSame.Unchanged != 4 || repSame.Update != 0 {
		t.Fatalf("re-import = %+v, want unchanged=4", repSame)
	}
	var totalOutbox int64
	db.Model(&models.KafkaOutboxEvent{}).Count(&totalOutbox)
	if totalOutbox != 4 {
		t.Fatalf("outbox count grew on unchanged re-import: %d", totalOutbox)
	}

	// Update Accounts Payable department to IT Operations.
	wbUpd := buildCRPWorkbook(t, "", [][]any{
		auHeaders(),
		{"Accounts Payable", "Finance", nil, "IT Operations"},
	})
	pUpd, _ := importer.ReadWorkbook(wbUpd, s, importer.DefaultLimits())
	repUpd, err := importer.Run(ctx, s, pUpd, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Update Run: %v", err)
	}
	if repUpd.Update != 1 || repUpd.Unchanged != 0 {
		t.Fatalf("update = %+v, want update=1", repUpd)
	}
	var apAfter models.CorporateAuditUniverse
	_ = db.First(&apAfter, "id = ?", apNode.ID).Error
	if apAfter.DepartmentID == nil || *apAfter.DepartmentID != deptIT.ID {
		t.Fatalf("apNode DepartmentID after update = %v, want %s", apAfter.DepartmentID, deptIT.ID)
	}
	var outboxUpdated int64
	db.Model(&models.KafkaOutboxEvent{}).Where("event_type = ?", kafka.EventEntityUpdated).Count(&outboxUpdated)
	if outboxUpdated != 1 {
		t.Fatalf("outbox entity.updated = %d, want 1", outboxUpdated)
	}
}

func TestAuditUniverse_HierarchyAndValidationErrors(t *testing.T) {
	db, s := setupAuditUniverseTest(t, fakeDepartments{depts: []masterclient.Department{deptFin, deptDup1, deptDup2}})
	rootDB := models.CorporateAuditUniverse{ID: uuid.New(), Name: "Existing Root"}
	childDB := models.CorporateAuditUniverse{ID: uuid.New(), Name: "Existing Sub", ParentID: &rootDB.ID}
	_ = db.Create(&rootDB).Error
	_ = db.Create(&childDB).Error

	wb := buildCRPWorkbook(t, "", [][]any{
		auHeaders(),
		// Row 2: valid root for intra-file tests + dup check.
		{"Ops Root", nil, "Finance", "Finance"},
		// Row 3: valid child under row 2.
		{"Ops Sub", "Ops Root", "Treasury", "Finance"},
		// Row 4: self-reference.
		{"Self Node", "Self Node", nil, nil},
		// Row 5: PARENT_ORDER ("Late Root" appears on row 6).
		{"Child First", "Late Root", nil, nil},
		// Row 6: Late Root.
		{"Late Root", nil, nil, nil},
		// Row 7: intra-file depth > 2 (referencing level-2 "Ops Sub" on row 3).
		{"Grandchild", "Ops Sub", nil, nil},
		// Row 8: DB depth > 2 (referencing existing level-2 childDB).
		{"Under Existing Sub", "Existing Sub", nil, nil},
		// Row 9: unknown parent.
		{"Orphan", "Missing Parent", nil, nil},
		// Row 10: unknown standard universe.
		{"Bad Std", nil, "Nonexistent Standard", nil},
		// Row 11: unknown department.
		{"Bad Dept", nil, nil, "Missing Dept"},
		// Row 12: ambiguous department name.
		{"Amb Dept", nil, nil, "Shared Division"},
		// Row 13: duplicate (parent, name) of row 2.
		{"ops root", nil, nil, nil},
	})
	parsed, ferr := importer.ReadWorkbook(wb, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(context.Background(), s, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("DryRun: %v", err)
	}
	if rep.Create != 3 || rep.Invalid != 9 {
		t.Fatalf("report = %+v, want create=3 invalid=9", rep)
	}

	errByRow := map[int][]string{}
	for _, e := range rep.Errors {
		errByRow[e.Row] = append(errByRow[e.Row], e.Code)
	}
	containsCode := func(row int, code string) bool {
		for _, c := range errByRow[row] {
			if c == code {
				return true
			}
		}
		return false
	}
	expectations := map[int]string{
		4:  codeSelfReference,
		5:  codeParentOrder,
		7:  codeUniverseDepthExceeded,
		8:  codeUniverseDepthExceeded,
		9:  codeReferenceNotFound,
		10: codeReferenceNotFound,
		11: codeReferenceNotFound,
		12: codeAmbiguousReference,
		13: importer.CodeDuplicateInFile,
	}
	for r, want := range expectations {
		if !containsCode(r, want) {
			t.Errorf("row %d errors = %v, want %s", r, errByRow[r], want)
		}
	}

	// Department master down -> DEPARTMENT_MASTER_UNAVAILABLE when department cell is populated.
	_, sDown := setupAuditUniverseTest(t, fakeDepartments{err: errors.New("dept down")})
	wbDown := buildCRPWorkbook(t, "", [][]any{
		auHeaders(),
		{"Some Entity", nil, nil, "Finance"},
	})
	pDown, _ := importer.ReadWorkbook(wbDown, sDown, importer.DefaultLimits())
	repDown, _ := importer.Run(context.Background(), sDown, pDown, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if repDown.Invalid != 1 || len(repDown.Errors) == 0 || repDown.Errors[0].Code != codeDepartmentMasterUnavailable {
		t.Fatalf("expected DEPARTMENT_MASTER_UNAVAILABLE, got %+v", repDown)
	}
}

func TestAuditUniverse_CustomAuditSpreadsheetAutoMapping(t *testing.T) {
	db, s := setupAuditUniverseTest(t, fakeDepartments{depts: []masterclient.Department{deptFin}})
	ctx := context.Background()

	custom := buildCRPWorkbook(t, "Daftar Semesta Audit 2026", [][]any{
		{"DAFTAR AUDIT UNIVERSE KORPORAT"},
		{nil},
		{"Divisi", "Induk Entitas", "Nama Entitas", "Referensi Standar"},
		{"Finance", nil, "Operasional Keuangan", "Finance"},
		{"Finance", "Operasional Keuangan", "Pengelolaan Hutang", "Accounts Payable"},
	})

	insp, ferr := importer.InspectWorkbook(ctx, custom, s, importer.DefaultLimits(), importer.InspectOptions{})
	if ferr != nil {
		t.Fatalf("InspectWorkbook: %v", ferr)
	}
	if insp.SelectedSheet != "Daftar Semesta Audit 2026" || insp.HeaderRow != 3 || len(insp.MissingRequired) != 0 {
		t.Fatalf("InspectWorkbook = %+v", insp)
	}

	var colMappings []importer.ColumnMapping
	for _, sg := range insp.Suggestions {
		if sg.SourceIndex != nil {
			idx := *sg.SourceIndex
			colMappings = append(colMappings, importer.ColumnMapping{
				ColumnKey:    sg.ColumnKey,
				SourceHeader: sg.SourceHeader,
				SourceIndex:  &idx,
			})
		}
	}
	spec := &importer.MappingSpec{
		Sheet:     insp.SelectedSheet,
		HeaderRow: insp.HeaderRow,
		Columns:   colMappings,
		ValueMaps: insp.SuggestedValueMaps,
	}
	parsed, ferr := importer.ReadWorkbookWithMapping(custom, s, importer.DefaultLimits(), spec)
	if ferr != nil {
		t.Fatalf("ReadWorkbookWithMapping: %v", ferr)
	}
	rep, err := importer.Run(ctx, s, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Create != 2 || rep.Invalid != 0 {
		t.Fatalf("Run = %+v, want create=2 invalid=0", rep)
	}

	var root, child models.CorporateAuditUniverse
	if err := db.First(&root, "parent_id IS NULL AND name = ?", "Operasional Keuangan").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&child, "parent_id = ? AND name = ?", root.ID, "Pengelolaan Hutang").Error; err != nil {
		t.Fatal(err)
	}
}
