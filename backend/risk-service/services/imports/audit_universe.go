package imports

import (
	"context"
	"errors"
	"log"
	"sort"
	"strings"
	"time"

	"risk-service/models"
	"risk-service/pkg/importer"
	"risk-service/pkg/kafka"
	"risk-service/pkg/masterclient"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	codeSelfReference         = "SELF_REFERENCE"
	codeParentOrder           = "PARENT_ORDER"
	codeCircularReference     = "CIRCULAR_REFERENCE"
	codeUniverseDepthExceeded = "UNIVERSE_DEPTH_EXCEEDED"
)

func newAuditUniverseSchema(db *gorm.DB, departments masterclient.DepartmentLister, events *kafka.Publisher) *importer.Schema {
	h := &auditUniverseHandler{
		db:          db,
		departments: departments,
		events:      events,
	}
	return &importer.Schema{
		Module:     "risk.audit_universe",
		Title:      "Audit Universe",
		Group:      "Risk Profile & Audit Universe",
		Version:    1,
		KeyColumns: []string{"parent", "name"},
		Roles:      DefaultImportRoles,
		Notes: []string{
			"Kunci alami upsert adalah kombinasi Entitas Induk (kosong untuk entitas level 1) dan Nama Entitas Audit.",
			"Hierarki Audit Universe maksimal 2 tingkat (Entitas Induk -> Sub-Entitas) mengikuti tampilan UI. Jika Entitas Induk baru juga ada di file yang sama, tempatkan baris induk sebelum baris sub-entitas.",
			"Referensi Standard Universe dan Departemen bersifat opsional; pada pembaruan data yang sudah ada, kolom opsional yang dikosongkan mempertahankan nilai sebelumnya.",
		},
		Columns: []importer.Column{
			{
				Key:      "name",
				Header:   "Nama Entitas Audit",
				Aliases:  []string{"Entity Name", "Audit Entity", "Auditable Entity", "Audit Universe", "Name", "Nama Entitas", "Nama", "Entitas", "Sub Entitas", "Sub-Entity"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   200,
				Help:     "Nama entitas atau sub-entitas audit (maks. 200 karakter).",
				Example:  "Accounts Payable",
			},
			{
				Key:     "parent",
				Header:  "Entitas Induk",
				Aliases: []string{"Parent", "Parent Entity", "Parent Universe", "Induk", "Induk Entitas", "Parent Name", "Kategori Induk", "Root Entity"},
				Type:    importer.TypeString,
				MaxLen:  200,
				Help:    "Opsional: nama Entitas Induk level 1 (kosongkan untuk entitas tingkat utama; baris induk baru harus berada di atas sub-entitas).",
				Example: "Finance",
				Options: func(ctx context.Context) ([]string, error) {
					if db == nil {
						return nil, nil
					}
					var roots []models.CorporateAuditUniverse
					if err := db.WithContext(ctx).Where("parent_id IS NULL").Order("name ASC").Find(&roots).Error; err != nil {
						return nil, nil
					}
					seen := make(map[string]bool, len(roots))
					var out []string
					for _, r := range roots {
						n := strings.TrimSpace(r.Name)
						if n == "" || seen[n] {
							continue
						}
						seen[n] = true
						out = append(out, n)
					}
					sort.Strings(out)
					return out, nil
				},
			},
			{
				Key:     "standard_universe",
				Header:  "Referensi Standard Universe",
				Aliases: []string{"Standard Universe", "Standard Audit Universe", "Standard Entity", "Standar Universe", "Referensi Standar", "Standard Library"},
				Type:    importer.TypeString,
				MaxLen:  200,
				Help:    "Opsional: nama referensi dari Standard Audit Universe.",
				Example: "Accounts Payable",
				Options: func(ctx context.Context) ([]string, error) {
					if db == nil {
						return nil, nil
					}
					var stds []models.StandardAuditUniverse
					if err := db.WithContext(ctx).Order("name ASC").Find(&stds).Error; err != nil {
						return nil, nil
					}
					seen := make(map[string]bool, len(stds))
					var out []string
					for _, s := range stds {
						n := strings.TrimSpace(s.Name)
						if n == "" || seen[n] {
							continue
						}
						seen[n] = true
						out = append(out, n)
					}
					sort.Strings(out)
					return out, nil
				},
			},
			{
				Key:     "department",
				Header:  "Departemen",
				Aliases: []string{"Department", "Unit Kerja", "Divisi", "Dept", "Department Name", "Nama Departemen", "Kode Departemen", "Department Owner"},
				Type:    importer.TypeString,
				MaxLen:  100,
				Help:    "Opsional: nama atau kode departemen pemilik dari Master Department.",
				Example: "Finance",
				Options: func(ctx context.Context) ([]string, error) {
					return activeDepartmentOptions(ctx, departments)
				},
			},
		},
		Handler: h,
	}
}

type auditUniverseHandler struct {
	db          *gorm.DB
	departments masterclient.DepartmentLister
	events      *kafka.Publisher
}

func universeEntityData(node models.CorporateAuditUniverse) kafka.EntityData {
	var parentStr, stdStr *string
	if node.ParentID != nil {
		s := node.ParentID.String()
		parentStr = &s
	}
	if node.StandardAuditUniverseID != nil {
		s := node.StandardAuditUniverseID.String()
		stdStr = &s
	}
	return kafka.EntityData{
		ID:                      node.ID.String(),
		Name:                    node.Name,
		ParentID:                parentStr,
		StandardAuditUniverseID: stdStr,
	}
}

func (h *auditUniverseHandler) resolveParentInDB(ctx context.Context, raw string) (*models.CorporateAuditUniverse, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}

	if id, err := uuid.Parse(trimmed); err == nil && id != uuid.Nil {
		var node models.CorporateAuditUniverse
		qerr := h.db.WithContext(ctx).First(&node, "id = ?", id).Error
		if errors.Is(qerr, gorm.ErrRecordNotFound) {
			return nil, &importer.CellError{
				Column:  "parent",
				Header:  "Entitas Induk",
				Code:    codeReferenceNotFound,
				Message: "Parent entity not found in Audit Universe",
				Value:   raw,
			}
		}
		if qerr != nil {
			return nil, &importer.CellError{
				Column:  "parent",
				Header:  "Entitas Induk",
				Code:    importer.CodeRowFailed,
				Message: qerr.Error(),
				Value:   raw,
			}
		}
		if node.ParentID != nil {
			return nil, &importer.CellError{
				Column:  "parent",
				Header:  "Entitas Induk",
				Code:    codeUniverseDepthExceeded,
				Message: "Audit Universe hierarchy cannot exceed 2 levels (Entity -> Sub-Entity)",
				Value:   raw,
			}
		}
		return &node, nil
	}

	var matches []models.CorporateAuditUniverse
	if err := h.db.WithContext(ctx).
		Where("LOWER(TRIM(name)) = LOWER(?)", trimmed).
		Order("created_at ASC").
		Find(&matches).Error; err != nil {
		return nil, &importer.CellError{
			Column:  "parent",
			Header:  "Entitas Induk",
			Code:    importer.CodeRowFailed,
			Message: err.Error(),
			Value:   raw,
		}
	}

	var roots, children []models.CorporateAuditUniverse
	for _, m := range matches {
		if m.ParentID == nil {
			roots = append(roots, m)
		} else {
			children = append(children, m)
		}
	}

	if len(roots) == 1 {
		r := roots[0]
		return &r, nil
	}
	if len(roots) > 1 {
		return nil, &importer.CellError{
			Column:  "parent",
			Header:  "Entitas Induk",
			Code:    codeAmbiguousReference,
			Message: "More than one root Audit Universe entity matches this parent name",
			Value:   raw,
		}
	}
	if len(children) > 0 {
		return nil, &importer.CellError{
			Column:  "parent",
			Header:  "Entitas Induk",
			Code:    codeUniverseDepthExceeded,
			Message: "Audit Universe hierarchy cannot exceed 2 levels (Entity -> Sub-Entity)",
			Value:   raw,
		}
	}

	return nil, &importer.CellError{
		Column:  "parent",
		Header:  "Entitas Induk",
		Code:    codeReferenceNotFound,
		Message: "Parent entity not found in Audit Universe",
		Value:   raw,
	}
}

func (h *auditUniverseHandler) Find(ctx context.Context, row importer.Row) (string, bool, error) {
	name := strings.TrimSpace(row.String("name"))
	if name == "" {
		return "", false, nil
	}

	var existing models.CorporateAuditUniverse
	if !row.Has("parent") {
		err := h.db.WithContext(ctx).
			Where("parent_id IS NULL AND LOWER(TRIM(name)) = LOWER(?)", name).
			Order("created_at ASC").
			First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		return existing.ID.String(), true, nil
	}

	parent, ce := h.resolveParentInDB(ctx, row.String("parent"))
	if ce != nil || parent == nil {
		return "", false, nil
	}
	err := h.db.WithContext(ctx).
		Where("parent_id = ? AND LOWER(TRIM(name)) = LOWER(?)", parent.ID, name).
		Order("created_at ASC").
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return existing.ID.String(), true, nil
}

func (h *auditUniverseHandler) hasUniverseCycle(ctx context.Context, selfID, parentID uuid.UUID) (bool, error) {
	visited := map[uuid.UUID]bool{selfID: true}
	cur := parentID
	for hop := 0; hop < 64; hop++ {
		if visited[cur] {
			return true, nil
		}
		visited[cur] = true
		var node models.CorporateAuditUniverse
		err := h.db.WithContext(ctx).Select("id, parent_id").First(&node, "id = ?", cur).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if node.ParentID == nil {
			return false, nil
		}
		cur = *node.ParentID
	}
	return false, nil
}

func (h *auditUniverseHandler) resolveStandardUniverse(ctx context.Context, raw string, hasParent bool, parentStdID *uuid.UUID, parentName string) (*uuid.UUID, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}

	if id, err := uuid.Parse(trimmed); err == nil && id != uuid.Nil {
		var rec models.StandardAuditUniverse
		qerr := h.db.WithContext(ctx).First(&rec, "id = ?", id).Error
		if errors.Is(qerr, gorm.ErrRecordNotFound) {
			return nil, &importer.CellError{
				Column:  "standard_universe",
				Header:  "Referensi Standard Universe",
				Code:    codeReferenceNotFound,
				Message: "Standard Audit Universe reference not found",
				Value:   raw,
			}
		}
		if qerr != nil {
			return nil, &importer.CellError{
				Column:  "standard_universe",
				Header:  "Referensi Standard Universe",
				Code:    importer.CodeRowFailed,
				Message: qerr.Error(),
				Value:   raw,
			}
		}
		return &rec.ID, nil
	}

	var matches []models.StandardAuditUniverse
	if err := h.db.WithContext(ctx).
		Where("LOWER(TRIM(name)) = LOWER(?)", trimmed).
		Find(&matches).Error; err != nil {
		return nil, &importer.CellError{
			Column:  "standard_universe",
			Header:  "Referensi Standard Universe",
			Code:    importer.CodeRowFailed,
			Message: err.Error(),
			Value:   raw,
		}
	}
	if len(matches) == 0 {
		return nil, &importer.CellError{
			Column:  "standard_universe",
			Header:  "Referensi Standard Universe",
			Code:    codeReferenceNotFound,
			Message: "Standard Audit Universe reference not found",
			Value:   raw,
		}
	}
	if len(matches) == 1 {
		id := matches[0].ID
		return &id, nil
	}

	var filtered []models.StandardAuditUniverse
	for _, m := range matches {
		if !hasParent && m.ParentID == nil {
			filtered = append(filtered, m)
		} else if hasParent && m.ParentID != nil {
			filtered = append(filtered, m)
		}
	}
	if len(filtered) == 1 {
		id := filtered[0].ID
		return &id, nil
	}

	if len(filtered) > 1 && hasParent {
		if parentStdID != nil {
			var byStdParent []models.StandardAuditUniverse
			for _, m := range filtered {
				if m.ParentID != nil && *m.ParentID == *parentStdID {
					byStdParent = append(byStdParent, m)
				}
			}
			if len(byStdParent) == 1 {
				id := byStdParent[0].ID
				return &id, nil
			}
		}
		wantParentName := strings.TrimSpace(parentName)
		if wantParentName != "" {
			var pIDs []uuid.UUID
			for _, m := range filtered {
				if m.ParentID != nil {
					pIDs = append(pIDs, *m.ParentID)
				}
			}
			if len(pIDs) > 0 {
				var stdParents []models.StandardAuditUniverse
				_ = h.db.WithContext(ctx).Where("id IN ?", pIDs).Find(&stdParents).Error
				parentNameByID := make(map[uuid.UUID]string, len(stdParents))
				for _, sp := range stdParents {
					parentNameByID[sp.ID] = strings.TrimSpace(sp.Name)
				}
				var byName []models.StandardAuditUniverse
				for _, m := range filtered {
					if m.ParentID != nil && strings.EqualFold(parentNameByID[*m.ParentID], wantParentName) {
						byName = append(byName, m)
					}
				}
				if len(byName) == 1 {
					id := byName[0].ID
					return &id, nil
				}
			}
		}
	}

	return nil, &importer.CellError{
		Column:  "standard_universe",
		Header:  "Referensi Standard Universe",
		Code:    codeAmbiguousReference,
		Message: "Standard Audit Universe reference matches multiple entries; use its UUID",
		Value:   raw,
	}
}

func (h *auditUniverseHandler) Validate(ctx context.Context, row importer.Row, exists bool) []importer.CellError {
	var errs []importer.CellError
	name := strings.TrimSpace(row.String("name"))
	if name == "" {
		errs = append(errs, importer.CellError{
			Column:  "name",
			Header:  "Nama Entitas Audit",
			Code:    importer.CodeRequired,
			Message: "A value is required",
			Value:   row.String("name"),
		})
	}

	var existing *models.CorporateAuditUniverse
	if exists {
		if id, found, err := h.Find(ctx, row); err == nil && found {
			var rec models.CorporateAuditUniverse
			if err := h.db.WithContext(ctx).First(&rec, "id = ?", id).Error; err == nil {
				existing = &rec
			}
		}
	}

	hasParent := row.Has("parent")
	var parentStdID *uuid.UUID
	parentName := ""

	if hasParent {
		parentRaw := strings.TrimSpace(row.String("parent"))
		parentName = parentRaw
		if strings.EqualFold(parentRaw, name) {
			errs = append(errs, importer.CellError{
				Column:  "parent",
				Header:  "Entitas Induk",
				Code:    codeSelfReference,
				Message: "An Audit Universe entity cannot reference itself as its own parent",
				Value:   row.String("parent"),
			})
		} else {
			parent, ce := h.resolveParentInDB(ctx, parentRaw)
			switch {
			case ce == nil && parent != nil:
				parentStdID = parent.StandardAuditUniverseID
				parentName = parent.Name
				if existing != nil {
					if parent.ID == existing.ID {
						errs = append(errs, importer.CellError{
							Column:  "parent",
							Header:  "Entitas Induk",
							Code:    codeSelfReference,
							Message: "An Audit Universe entity cannot reference itself as its own parent",
							Value:   row.String("parent"),
						})
					} else if cyc, cerr := h.hasUniverseCycle(ctx, existing.ID, parent.ID); cerr == nil && cyc {
						errs = append(errs, importer.CellError{
							Column:  "parent",
							Header:  "Entitas Induk",
							Code:    codeCircularReference,
							Message: "Parent selection creates a circular hierarchy",
							Value:   row.String("parent"),
						})
					} else {
						var childCount int64
						_ = h.db.WithContext(ctx).Model(&models.CorporateAuditUniverse{}).Where("parent_id = ?", existing.ID).Count(&childCount).Error
						if childCount > 0 {
							errs = append(errs, importer.CellError{
								Column:  "parent",
								Header:  "Entitas Induk",
								Code:    codeUniverseDepthExceeded,
								Message: "Audit Universe hierarchy cannot exceed 2 levels (Entity -> Sub-Entity)",
								Value:   row.String("parent"),
							})
						}
					}
				}
			case ce != nil && ce.Code == codeReferenceNotFound:
				var matchedRow *importer.Row
				for _, br := range importer.BatchRows(ctx) {
					if br.Num == row.Num {
						continue
					}
					if strings.EqualFold(strings.TrimSpace(br.String("name")), parentRaw) {
						cp := br
						matchedRow = &cp
						break
					}
				}
				switch {
				case matchedRow != nil && matchedRow.Num > row.Num:
					errs = append(errs, importer.CellError{
						Column:  "parent",
						Header:  "Entitas Induk",
						Code:    codeParentOrder,
						Message: "Parent entity appears on a later row; place parent rows before child rows",
						Value:   row.String("parent"),
					})
				case matchedRow != nil && matchedRow.Num < row.Num:
					if matchedRow.Has("parent") {
						errs = append(errs, importer.CellError{
							Column:  "parent",
							Header:  "Entitas Induk",
							Code:    codeUniverseDepthExceeded,
							Message: "Audit Universe hierarchy cannot exceed 2 levels (Entity -> Sub-Entity)",
							Value:   row.String("parent"),
						})
					} else {
						parentName = strings.TrimSpace(matchedRow.String("name"))
					}
				default:
					errs = append(errs, *ce)
				}
			case ce != nil:
				errs = append(errs, *ce)
			}
		}
	}

	if row.Has("standard_universe") {
		if _, ce := h.resolveStandardUniverse(ctx, row.String("standard_universe"), hasParent, parentStdID, parentName); ce != nil {
			errs = append(errs, *ce)
		}
	}

	if row.Has("department") {
		if _, ce := resolveMasterDepartment(ctx, h.departments, row.String("department"), false); ce != nil {
			errs = append(errs, *ce)
		}
	}

	return errs
}

func (h *auditUniverseHandler) Create(ctx context.Context, row importer.Row) error {
	name := truncateRunes(strings.TrimSpace(row.String("name")), 200)

	hasParent := row.Has("parent")
	var parentID, parentStdID *uuid.UUID
	parentName := ""
	if hasParent {
		parent, ce := h.resolveParentInDB(ctx, row.String("parent"))
		if ce != nil {
			return errors.New(ce.Message)
		}
		if parent != nil {
			pid := parent.ID
			parentID = &pid
			parentStdID = parent.StandardAuditUniverseID
			parentName = parent.Name
		}
	}

	var stdID *uuid.UUID
	if row.Has("standard_universe") {
		id, ce := h.resolveStandardUniverse(ctx, row.String("standard_universe"), hasParent, parentStdID, parentName)
		if ce != nil {
			return errors.New(ce.Message)
		}
		stdID = id
	}

	var deptID *uuid.UUID
	if row.Has("department") {
		dept, ce := resolveMasterDepartment(ctx, h.departments, row.String("department"), false)
		if ce != nil {
			return errors.New(ce.Message)
		}
		if dept != nil {
			did := dept.ID
			deptID = &did
		}
	}

	now := time.Now()
	node := models.CorporateAuditUniverse{
		ID:                      uuid.New(),
		StandardAuditUniverseID: stdID,
		Name:                    name,
		ParentID:                parentID,
		DepartmentID:            deptID,
		CreatedAt:               now,
		UpdatedAt:               now,
	}
	if err := h.db.WithContext(ctx).Create(&node).Error; err != nil {
		return err
	}

	if err := h.events.PublishEntity(ctx, kafka.EventEntityCreated, universeEntityData(node)); err != nil {
		log.Printf("audit universe import event %s for %s not published: %v", kafka.EventEntityCreated, node.ID, err)
	}
	return nil
}

func (h *auditUniverseHandler) Update(ctx context.Context, id string, row importer.Row) (bool, error) {
	nodeID, err := uuid.Parse(id)
	if err != nil {
		return false, err
	}
	var existing models.CorporateAuditUniverse
	if err := h.db.WithContext(ctx).First(&existing, "id = ?", nodeID).Error; err != nil {
		return false, err
	}

	name := truncateRunes(strings.TrimSpace(row.String("name")), 200)
	if strings.EqualFold(strings.TrimSpace(existing.Name), name) {
		name = strings.TrimSpace(existing.Name)
	}

	hasParent := row.Has("parent")
	parentID := existing.ParentID
	var parentStdID *uuid.UUID
	parentName := ""
	if hasParent {
		parent, ce := h.resolveParentInDB(ctx, row.String("parent"))
		if ce != nil {
			return false, errors.New(ce.Message)
		}
		if parent != nil {
			pid := parent.ID
			parentID = &pid
			parentStdID = parent.StandardAuditUniverseID
			parentName = parent.Name
		} else {
			parentID = nil
		}
	} else {
		parentID = nil
	}

	stdID := existing.StandardAuditUniverseID
	if row.Has("standard_universe") {
		resolvedStd, ce := h.resolveStandardUniverse(ctx, row.String("standard_universe"), hasParent, parentStdID, parentName)
		if ce != nil {
			return false, errors.New(ce.Message)
		}
		stdID = resolvedStd
	}

	deptID := existing.DepartmentID
	if row.Has("department") {
		dept, ce := resolveMasterDepartment(ctx, h.departments, row.String("department"), false)
		if ce != nil {
			return false, errors.New(ce.Message)
		}
		if dept != nil {
			did := dept.ID
			deptID = &did
		}
	}

	uuidPtrEq := func(a, b *uuid.UUID) bool {
		if a == nil && b == nil {
			return true
		}
		if a == nil || b == nil {
			return false
		}
		return *a == *b
	}

	if existing.Name == name &&
		uuidPtrEq(existing.ParentID, parentID) &&
		uuidPtrEq(existing.StandardAuditUniverseID, stdID) &&
		uuidPtrEq(existing.DepartmentID, deptID) {
		return false, nil
	}

	existing.Name = name
	existing.ParentID = parentID
	existing.StandardAuditUniverseID = stdID
	existing.DepartmentID = deptID
	existing.UpdatedAt = time.Now()

	if err := h.db.WithContext(ctx).Save(&existing).Error; err != nil {
		return false, err
	}

	if err := h.events.PublishEntity(ctx, kafka.EventEntityUpdated, universeEntityData(existing)); err != nil {
		log.Printf("audit universe import event %s for %s not published: %v", kafka.EventEntityUpdated, existing.ID, err)
	}
	return true, nil
}
