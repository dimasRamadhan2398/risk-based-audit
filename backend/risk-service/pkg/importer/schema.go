// Package importer is the generic "Import Data" (Excel) engine of AuditSphere.
//
// A module describes itself with a Schema (columns, natural key, who may
// import, and a Handler that reads/writes through the module's own service
// layer). The package then provides: an .xlsx template generator, a workbook
// reader/validator, a dry-run + upsert engine, a persisted job log and the
// HTTP endpoints.
//
// Source of truth: backend/shared/importer. Every service gets an identical
// copy in <service>/pkg/importer (see backend/scripts/sync-importer.sh); do not
// edit the copies. The package must therefore only use the standard library,
// excelize, uuid, gin and gorm, and must never import its own module path.
package importer

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// SchemaVersion of the template layout. Bumped when the generated workbook
// structure (not a module's columns) changes.
const SchemaVersion = 1

// ColumnType is the data type of a template column.
type ColumnType string

const (
	TypeString  ColumnType = "string"
	TypeInt     ColumnType = "int"
	TypeDecimal ColumnType = "decimal"
	TypeBool    ColumnType = "bool"
	TypeDate    ColumnType = "date"
	TypeEnum    ColumnType = "enum"
)

// Column describes one template column.
type Column struct {
	// Key is the stable machine name used in Row.Values and in error codes.
	Key string
	// Header is the text of the header cell in the generated template.
	Header string
	// Aliases are other header spellings accepted when reading a workbook.
	Aliases []string
	Type    ColumnType
	// Required columns must be present in the file and non-empty in every row.
	Required bool
	// MaxLen limits string length in characters (0 = no limit).
	MaxLen int
	// Min / Max bound int and decimal values.
	Min, Max *float64
	// Enum lists the canonical values of a TypeEnum column. Matching is
	// case-insensitive and the canonical spelling is stored.
	Enum []string
	// Options, when set, supplies the values offered in a dropdown (for
	// example the names of existing departments). It is advisory only: the
	// Handler decides whether a value is valid.
	Options func(ctx context.Context) ([]string, error)
	// Help is shown in the instruction sheet; Example is a sample value.
	Help    string
	Example string
}

// Row is one data row of the workbook after type conversion.
type Row struct {
	// Num is the 1-based Excel row number (header is row 1).
	Num int
	// Values holds typed values by Column.Key: string, int64, float64, bool or
	// time.Time. A blank optional cell has no entry.
	Values map[string]any
}

// String returns the string value of key ("" when blank).
func (r Row) String(key string) string {
	if v, ok := r.Values[key].(string); ok {
		return v
	}
	return ""
}

// Has reports whether the cell was filled.
func (r Row) Has(key string) bool { _, ok := r.Values[key]; return ok }

// Int returns the int value of key.
func (r Row) Int(key string) (int64, bool) { v, ok := r.Values[key].(int64); return v, ok }

// Float returns the decimal value of key (ints are widened).
func (r Row) Float(key string) (float64, bool) {
	switch v := r.Values[key].(type) {
	case float64:
		return v, true
	case int64:
		return float64(v), true
	}
	return 0, false
}

// Bool returns the bool value of key.
func (r Row) Bool(key string) (value, ok bool) { v, ok := r.Values[key].(bool); return v, ok }

// CellError is a problem found in one cell (or, with Column == "", a whole row).
type CellError struct {
	Row     int    `json:"row"`
	Column  string `json:"column,omitempty"` // Column.Key
	Header  string `json:"header,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Value   string `json:"value,omitempty"`
}

// Handler connects a Schema to the module's own service layer. Writing through
// the service (not straight to the table) keeps the module's business rules,
// audit trail and events intact.
type Handler interface {
	// Find returns the existing record for the natural key of row. id is an
	// opaque identifier passed back to Update.
	Find(ctx context.Context, row Row) (id string, found bool, err error)
	// Validate applies module business rules (references exist, hierarchy is
	// acyclic, ...). It runs for every row during preview and before commit
	// and must not write. found tells whether the row will update a record.
	Validate(ctx context.Context, row Row, found bool) []CellError
	// Create inserts a new record.
	Create(ctx context.Context, row Row) error
	// Update changes the record id. changed reports whether anything differed;
	// an unchanged row is counted as "unchanged" rather than "updated".
	Update(ctx context.Context, id string, row Row) (changed bool, err error)
}

// PostCommitHandler is an optional interface a Handler may implement to run
// cleanup, pruning, or derived recomputation once after all planned rows have
// been written. It runs only on non-dry-run commits when no row write failed
// and at least one row was applied. applied contains every succeeded row from
// the commit plan (Create, Update, and Unchanged).
type PostCommitHandler interface {
	AfterCommit(ctx context.Context, applied []Row) error
}

// Schema describes one importable module.
type Schema struct {
	// Module is the unique id, "<service>.<entity>", e.g. "master.region".
	Module string
	Title  string
	// Group is the Import Center section, e.g. "Master Data".
	Group string
	// Version of this module's columns; stored on the template.
	Version int
	Columns []Column
	// KeyColumns are the Column.Keys forming the natural key used for upsert.
	KeyColumns []string
	// Roles allowed to import (case-insensitive). VIEWER must never be listed.
	Roles []string
	// Notes are extra lines for the instruction sheet.
	Notes   []string
	Handler Handler
}

// Validate checks the schema itself; called by Registry.Register.
func (s *Schema) Validate() error {
	if strings.TrimSpace(s.Module) == "" {
		return fmt.Errorf("importer: schema without module id")
	}
	if s.Handler == nil {
		return fmt.Errorf("importer: %s has no handler", s.Module)
	}
	if len(s.Columns) == 0 {
		return fmt.Errorf("importer: %s has no columns", s.Module)
	}
	if len(s.KeyColumns) == 0 {
		return fmt.Errorf("importer: %s has no natural key", s.Module)
	}
	if len(s.Roles) == 0 {
		return fmt.Errorf("importer: %s has no allowed roles", s.Module)
	}
	for _, r := range s.Roles {
		if strings.EqualFold(strings.TrimSpace(r), "VIEWER") {
			return fmt.Errorf("importer: %s must not allow VIEWER", s.Module)
		}
	}
	keys := map[string]bool{}
	headerOwner := map[string]string{} // normalized header -> column key
	for _, c := range s.Columns {
		if c.Key == "" || c.Header == "" {
			return fmt.Errorf("importer: %s has a column without key/header", s.Module)
		}
		if keys[c.Key] {
			return fmt.Errorf("importer: %s repeats column key %q", s.Module, c.Key)
		}
		keys[c.Key] = true
		names := append([]string{c.Header, c.Key}, c.Aliases...)
		for _, n := range names {
			nh := NormalizeHeader(n)
			if nh == "" {
				return fmt.Errorf("importer: %s column %q has an empty header/alias", s.Module, c.Key)
			}
			// A column may spell the same normalized name twice (Header "Code",
			// Key "code"); two different columns may not share one.
			if owner, taken := headerOwner[nh]; taken && owner != c.Key {
				return fmt.Errorf("importer: %s header %q of %q collides with %q", s.Module, n, c.Key, owner)
			}
			headerOwner[nh] = c.Key
		}
		if c.Type == TypeEnum && len(c.Enum) == 0 {
			return fmt.Errorf("importer: %s enum column %q has no values", s.Module, c.Key)
		}
		switch c.Type {
		case TypeString, TypeInt, TypeDecimal, TypeBool, TypeDate, TypeEnum:
		default:
			return fmt.Errorf("importer: %s column %q has unknown type %q", s.Module, c.Key, c.Type)
		}
	}
	hasRequiredKey := false
	for _, k := range s.KeyColumns {
		c := s.column(k)
		if c == nil {
			return fmt.Errorf("importer: %s key column %q is not a column", s.Module, k)
		}
		if c.Required {
			hasRequiredKey = true
		}
	}
	if !hasRequiredKey {
		return fmt.Errorf("importer: %s natural key must include at least one required column", s.Module)
	}
	return nil
}

func (s *Schema) column(key string) *Column {
	for i := range s.Columns {
		if s.Columns[i].Key == key {
			return &s.Columns[i]
		}
	}
	return nil
}

// AllowedFor reports whether any of roles may import this module.
func (s *Schema) AllowedFor(roles []string) bool {
	for _, have := range roles {
		for _, want := range s.Roles {
			if strings.EqualFold(strings.TrimSpace(have), strings.TrimSpace(want)) {
				return true
			}
		}
	}
	return false
}

// Registry holds the schemas a service exposes.
type Registry struct {
	mu      sync.RWMutex
	schemas map[string]*Schema
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{schemas: map[string]*Schema{}} }

// Register adds a schema; it panics on an invalid or duplicate schema because
// that is a programming error found at start-up.
func (r *Registry) Register(s *Schema) {
	if err := s.Validate(); err != nil {
		panic(err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.schemas[s.Module]; dup {
		panic(fmt.Sprintf("importer: module %s registered twice", s.Module))
	}
	r.schemas[s.Module] = s
}

// Get returns a schema by module id.
func (r *Registry) Get(module string) (*Schema, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.schemas[module]
	return s, ok
}

// List returns all schemas sorted by group, then title.
func (r *Registry) List() []*Schema {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Schema, 0, len(r.schemas))
	for _, s := range r.schemas {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// NormalizeHeader folds a header for comparison: lower case, no trailing
// required-marker, and every run of space/underscore/dash/dot collapsed away.
// "Kode Region *", "kode_region" and "KODE-REGION" all become "koderegion".
func NormalizeHeader(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r == '*':
			continue
		case unicode.IsSpace(r), r == '_', r == '-', r == '.', r == '/', r == '\u00a0':
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
