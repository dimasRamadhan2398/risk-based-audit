package importer

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Action is what happens (or would happen) to a row.
type Action string

const (
	ActionCreate    Action = "create"
	ActionUpdate    Action = "update"
	ActionUnchanged Action = "unchanged"
	ActionInvalid   Action = "invalid"
	ActionFailed    Action = "failed"
	ActionSkipped   Action = "skipped"
)

// RowResult is the outcome of one row.
type RowResult struct {
	Row    int    `json:"row"`
	Key    string `json:"key"`
	Action Action `json:"action"`
}

// Report summarises a preview (DryRun) or a commit.
type Report struct {
	DryRun bool `json:"dry_run"`
	Total  int  `json:"total"`
	// Create/Update count planned rows in a preview and applied rows in a
	// commit. Unchanged is only known after a commit.
	Create    int `json:"create"`
	Update    int `json:"update"`
	Unchanged int `json:"unchanged"`
	// Invalid rows failed validation; Failed rows passed validation but could
	// not be written; Skipped rows were left alone (invalid rows with
	// SkipInvalid, or rows after a write failure).
	Invalid int `json:"invalid"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
	// Stopped is true when a write failure ended the commit early.
	Stopped         bool        `json:"stopped"`
	Errors          []CellError `json:"errors"`
	ErrorsTruncated bool        `json:"errors_truncated"`
	// Rows lists the first PreviewRows rows.
	Rows []RowResult `json:"rows"`
	// IgnoredColumns are file columns that matched nothing.
	IgnoredColumns []string `json:"ignored_columns,omitempty"`
	// Transient holds per-commit one-time output (such as generated login
	// credentials) returned in the commit response and never persisted in DB.
	Transient map[string]any `json:"-"`
}

// ErrHasErrors is returned by a commit that was refused because rows are invalid
// and SkipInvalid is off. Nothing was written.
var ErrHasErrors = errors.New("importer: the file has rows with errors")

type batchRowsKey struct{}
type actorRolesKey struct{}
type commitExtrasKey struct{}

// BatchRows returns all syntactically valid rows of the current Run call in
// file order. Handlers may use it inside Validate to check intra-file parent
// references or uniqueness constraints without mutating shared state.
func BatchRows(ctx context.Context) []Row {
	rows, _ := ctx.Value(batchRowsKey{}).([]Row)
	return rows
}

// WithActorRoles attaches the caller's role names to ctx.
func WithActorRoles(ctx context.Context, roles []string) context.Context {
	cp := append([]string(nil), roles...)
	return context.WithValue(ctx, actorRolesKey{}, cp)
}

// ActorRoles returns the caller's role names stored by WithActorRoles.
func ActorRoles(ctx context.Context) []string {
	roles, _ := ctx.Value(actorRolesKey{}).([]string)
	return roles
}

// AddCommitExtra records a one-time item under key during a non-dry-run Run.
// Items are exposed once on Report.Transient["<key>"] (as []any) and never persisted.
func AddCommitExtra(ctx context.Context, key string, item any) {
	if ctx == nil || key == "" {
		return
	}
	store, _ := ctx.Value(commitExtrasKey{}).(map[string][]any)
	if store == nil {
		return
	}
	store[key] = append(store[key], item)
}

// RunOptions controls Run.
type RunOptions struct {
	// DryRun validates and plans without writing.
	DryRun bool
	// SkipInvalid commits the valid rows even when other rows have errors.
	SkipInvalid bool
}

type typedRow struct {
	Row
	key     string // normalized natural key
	display string
	errs    []CellError
}

// typeRows converts the raw cells to typed rows and applies the generic
// (schema-level) validation: required, type, range, length, enum and duplicate
// natural keys inside the file.
func typeRows(s *Schema, p *Parsed) []typedRow {
	out := make([]typedRow, 0, len(p.Rows))
	firstByKey := map[string]int{}
	for _, rr := range p.Rows {
		tr := typedRow{Row: Row{Num: rr.Num, Values: map[string]any{}}}
		for i := range s.Columns {
			c := &s.Columns[i]
			raw, present := rr.Cells[c.Key]
			if !present {
				if c.Required {
					tr.errs = append(tr.errs, cellErr(rr.Num, c, CodeRequired, "A value is required", ""))
				}
				continue
			}
			v, blank, cerr := coerce(c, raw)
			switch {
			case cerr != nil:
				tr.errs = append(tr.errs, cellErr(rr.Num, c, cerr.Code, cerr.Message, raw))
			case blank:
				if c.Required {
					tr.errs = append(tr.errs, cellErr(rr.Num, c, CodeRequired, "A value is required", ""))
				}
			default:
				tr.Values[c.Key] = v
			}
		}
		if len(tr.errs) == 0 {
			tr.key, tr.display = naturalKey(s, tr.Row)
			if first, dup := firstByKey[tr.key]; dup {
				tr.errs = append(tr.errs, CellError{Row: rr.Num, Code: CodeDuplicateInFile,
					Message: fmt.Sprintf("Same key as row %d; the key must be unique within the file", first), Value: tr.display})
			} else {
				firstByKey[tr.key] = rr.Num
			}
		}
		out = append(out, tr)
	}
	return out
}

func cellErr(row int, c *Column, code, msg, value string) CellError {
	if len(value) > 120 {
		value = value[:120] + "…"
	}
	return CellError{Row: row, Column: c.Key, Header: c.Header, Code: code, Message: msg, Value: value}
}

func naturalKey(s *Schema, r Row) (key, display string) {
	keyParts := make([]string, 0, len(s.KeyColumns))
	displayParts := make([]string, 0, len(s.KeyColumns))
	for _, k := range s.KeyColumns {
		v, ok := r.Values[k]
		if !ok || v == nil {
			keyParts = append(keyParts, "")
			continue
		}
		sv := strings.TrimSpace(fmt.Sprint(v))
		keyParts = append(keyParts, sv)
		if sv != "" {
			displayParts = append(displayParts, sv)
		}
	}
	return strings.ToLower(strings.Join(keyParts, "\x1f")), strings.Join(displayParts, " / ")
}

type planned struct {
	typedRow
	id    string
	found bool
}

// Run validates the parsed workbook against the schema and, unless DryRun,
// applies it as an upsert on the natural key.
//
// Validation of every row (generic + Handler.Validate) always happens first.
// A commit with invalid rows is refused (ErrHasErrors, nothing written) unless
// SkipInvalid is set. Writes go through the Handler one row at a time; because
// the service layers do not share a transaction, a write failure stops the run
// and leaves earlier rows applied. That is safe to retry: re-importing the same
// file upserts, so already-applied rows simply become "unchanged".
func Run(ctx context.Context, s *Schema, p *Parsed, lim Limits, opt RunOptions) (*Report, error) {
	rep := &Report{
		DryRun:         opt.DryRun,
		Total:          len(p.Rows),
		Errors:         []CellError{},
		Rows:           []RowResult{},
		IgnoredColumns: p.Unknown,
	}
	addErr := func(e CellError) {
		if len(rep.Errors) < lim.MaxErrorsStored {
			rep.Errors = append(rep.Errors, e)
		} else {
			rep.ErrorsTruncated = true
		}
	}
	addRow := func(r RowResult) {
		if len(rep.Rows) < lim.PreviewRows {
			rep.Rows = append(rep.Rows, r)
		}
	}

	rows := typeRows(s, p)
	validBatch := make([]Row, 0, len(rows))
	for _, tr := range rows {
		if len(tr.errs) == 0 {
			validBatch = append(validBatch, tr.Row)
		}
	}
	ctx = context.WithValue(ctx, batchRowsKey{}, validBatch)

	var plan []planned
	for _, tr := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		errs := tr.errs
		pl := planned{typedRow: tr}
		if len(errs) == 0 {
			id, found, err := s.Handler.Find(ctx, tr.Row)
			if err != nil {
				return nil, fmt.Errorf("lookup of row %d failed: %w", tr.Num, err)
			}
			pl.id, pl.found = id, found
			errs = s.Handler.Validate(ctx, tr.Row, found)
			for i := range errs {
				if errs[i].Row == 0 {
					errs[i].Row = tr.Num
				}
			}
		}
		if len(errs) > 0 {
			rep.Invalid++
			for _, e := range errs {
				addErr(e)
			}
			addRow(RowResult{Row: tr.Num, Key: tr.display, Action: ActionInvalid})
			continue
		}
		plan = append(plan, pl)
	}

	if opt.DryRun {
		for _, pl := range plan {
			a := ActionCreate
			if pl.found {
				a = ActionUpdate
				rep.Update++
			} else {
				rep.Create++
			}
			addRow(RowResult{Row: pl.Num, Key: pl.display, Action: a})
		}
		sortRows(rep)
		return rep, nil
	}

	if rep.Invalid > 0 && !opt.SkipInvalid {
		return rep, ErrHasErrors
	}
	rep.Skipped = rep.Invalid
	rep.Invalid = 0
	// Rows already listed as invalid become "skipped" in a commit report.
	for i := range rep.Rows {
		if rep.Rows[i].Action == ActionInvalid {
			rep.Rows[i].Action = ActionSkipped
		}
	}

	commitExtras := map[string][]any{}
	ctx = context.WithValue(ctx, commitExtrasKey{}, commitExtras)
	applied := make([]Row, 0, len(plan))

	for i, pl := range plan {
		if err := ctx.Err(); err != nil {
			rep.Stopped = true
			rep.Skipped += len(plan) - i
			return rep, err
		}
		var (
			action = ActionCreate
			err    error
		)
		if pl.found {
			var changed bool
			changed, err = s.Handler.Update(ctx, pl.id, pl.Row)
			action = ActionUpdate
			if err == nil && !changed {
				action = ActionUnchanged
			}
		} else {
			err = s.Handler.Create(ctx, pl.Row)
		}
		if err != nil {
			rep.Failed++
			addErr(CellError{Row: pl.Num, Code: CodeRowFailed, Message: shorten(err.Error(), 300), Value: pl.display})
			addRow(RowResult{Row: pl.Num, Key: pl.display, Action: ActionFailed})
			rep.Stopped = true
			rep.Skipped += len(plan) - i - 1
			break
		}
		applied = append(applied, pl.Row)
		switch action {
		case ActionCreate:
			rep.Create++
		case ActionUpdate:
			rep.Update++
		case ActionUnchanged:
			rep.Unchanged++
		}
		addRow(RowResult{Row: pl.Num, Key: pl.display, Action: action})
	}
	if rep.Failed == 0 && len(applied) > 0 {
		if pc, ok := s.Handler.(PostCommitHandler); ok {
			if err := pc.AfterCommit(ctx, applied); err != nil {
				addErr(CellError{Row: 0, Code: CodeRowFailed, Message: shorten(err.Error(), 300)})
				rep.Stopped = true
				sortRows(rep)
				if len(commitExtras) > 0 {
					rep.Transient = make(map[string]any, len(commitExtras))
					for k, v := range commitExtras {
						rep.Transient[k] = v
					}
				}
				return rep, fmt.Errorf("importer: post-commit failed: %w", err)
			}
		}
	}
	sortRows(rep)
	if len(commitExtras) > 0 {
		rep.Transient = make(map[string]any, len(commitExtras))
		for k, v := range commitExtras {
			rep.Transient[k] = v
		}
	}
	if rep.Failed > 0 {
		return rep, fmt.Errorf("importer: %d row(s) could not be written", rep.Failed)
	}
	return rep, nil
}

func sortRows(rep *Report) {
	// Invalid rows are listed before planned ones; present everything in file order.
	sort.SliceStable(rep.Rows, func(i, j int) bool { return rep.Rows[i].Row < rep.Rows[j].Row })
	sort.SliceStable(rep.Errors, func(i, j int) bool { return rep.Errors[i].Row < rep.Errors[j].Row })
}

func shorten(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
