package importer

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func parsedOf(t *testing.T, s *Schema, rows [][]any) *Parsed {
	t.Helper()
	p, ferr := ReadWorkbook(buildXLSX(t, stdHeader, rows), s, DefaultLimits())
	if ferr != nil {
		t.Fatalf("file error: %v", ferr)
	}
	return p
}

func TestRun_PreviewDoesNotWriteAndPlansUpsert(t *testing.T) {
	h := newFakeHandler()
	h.items["t-01"] = map[string]any{"code": "T-01"}
	s := testSchema(h)
	p := parsedOf(t, s, [][]any{
		{"T-01", "Existing", "ALPHA"},
		{"T-02", "Fresh", "beta"},
	})
	rep, err := Run(context.Background(), s, p, DefaultLimits(), RunOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Total != 2 || rep.Create != 1 || rep.Update != 1 || rep.Invalid != 0 {
		t.Errorf("report = %+v", rep)
	}
	if len(h.calls) != 0 {
		t.Errorf("preview wrote: %v", h.calls)
	}
}

func TestRun_CommitUpsertAndUnchanged(t *testing.T) {
	h := newFakeHandler()
	s := testSchema(h)
	rows := [][]any{{"T-01", "One", "ALPHA", 5}, {"T-02", "Two", "BETA"}}
	if _, err := Run(context.Background(), s, parsedOf(t, s, rows), DefaultLimits(), RunOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(h.items) != 2 {
		t.Fatalf("items = %d", len(h.items))
	}
	// Same file again: idempotent, both rows already match.
	rep, err := Run(context.Background(), s, parsedOf(t, s, rows), DefaultLimits(), RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Unchanged != 2 || rep.Create != 0 || rep.Update != 0 {
		t.Errorf("re-import report = %+v", rep)
	}
	// Change one row: becomes an update.
	rows[0][1] = "One renamed"
	rep, _ = Run(context.Background(), s, parsedOf(t, s, rows), DefaultLimits(), RunOptions{})
	if rep.Update != 1 || rep.Unchanged != 1 {
		t.Errorf("update report = %+v", rep)
	}
}

func TestRun_GenericValidationAndDuplicates(t *testing.T) {
	h := newFakeHandler()
	s := testSchema(h)
	p := parsedOf(t, s, [][]any{
		{"T-01", "ok", "ALPHA"},
		{"t-01", "dup of row 2 (case-insensitive)", "ALPHA"},
		{"T-03", nil, "ALPHA"},                      // missing required name
		{"T-04", "bad enum", "GAMMA"},               // invalid enum
		{"T-05", "bad qty", "ALPHA", 5000},          // out of range
		{"T-06", "bad date", "ALPHA", nil, nil, "x"}, // invalid date
	})
	rep, err := Run(context.Background(), s, p, DefaultLimits(), RunOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Create != 1 || rep.Invalid != 5 {
		t.Fatalf("report = create %d invalid %d, want 1/5", rep.Create, rep.Invalid)
	}
	codes := map[int]string{}
	for _, e := range rep.Errors {
		codes[e.Row] = e.Code
	}
	want := map[int]string{3: CodeDuplicateInFile, 4: CodeRequired, 5: CodeInvalidEnum, 6: CodeOutOfRange, 7: CodeInvalidDate}
	for row, code := range want {
		if codes[row] != code {
			t.Errorf("row %d code = %q, want %q", row, codes[row], code)
		}
	}
	// Errors are reported in row order.
	for i := 1; i < len(rep.Errors); i++ {
		if rep.Errors[i-1].Row > rep.Errors[i].Row {
			t.Fatal("errors not in row order")
		}
	}
}

func TestRun_BusinessValidationFromHandler(t *testing.T) {
	h := newFakeHandler()
	h.rejected["t-02"] = "department does not exist"
	s := testSchema(h)
	p := parsedOf(t, s, [][]any{{"T-01", "a", "ALPHA"}, {"T-02", "b", "ALPHA"}})
	rep, _ := Run(context.Background(), s, p, DefaultLimits(), RunOptions{DryRun: true})
	if rep.Invalid != 1 || rep.Errors[0].Row != 3 || rep.Errors[0].Code != "BUSINESS_RULE" {
		t.Fatalf("report = %+v", rep)
	}
}

func TestRun_CommitRefusedWithErrorsUnlessSkipInvalid(t *testing.T) {
	h := newFakeHandler()
	s := testSchema(h)
	rows := [][]any{{"T-01", "good", "ALPHA"}, {"T-02", "bad", "GAMMA"}, {"T-03", "good", "BETA"}}

	rep, err := Run(context.Background(), s, parsedOf(t, s, rows), DefaultLimits(), RunOptions{})
	if !errors.Is(err, ErrHasErrors) || rep == nil || rep.Invalid != 1 {
		t.Fatalf("err=%v rep=%+v", err, rep)
	}
	if len(h.items) != 0 {
		t.Fatalf("a refused commit wrote %d rows", len(h.items))
	}

	rep, err = Run(context.Background(), s, parsedOf(t, s, rows), DefaultLimits(), RunOptions{SkipInvalid: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Create != 2 || rep.Skipped != 1 || rep.Invalid != 0 || len(h.items) != 2 {
		t.Errorf("skip-invalid report = %+v, items=%d", rep, len(h.items))
	}
	var skipped bool
	for _, r := range rep.Rows {
		if r.Row == 3 && r.Action == ActionSkipped {
			skipped = true
		}
	}
	if !skipped {
		t.Errorf("row 3 should be listed as skipped: %+v", rep.Rows)
	}
}

func TestRun_WriteFailureStopsAndIsRetryable(t *testing.T) {
	h := newFakeHandler()
	h.failOn = "t-02"
	s := testSchema(h)
	rows := [][]any{{"T-01", "a", "ALPHA"}, {"T-02", "b", "ALPHA"}, {"T-03", "c", "ALPHA"}}
	rep, err := Run(context.Background(), s, parsedOf(t, s, rows), DefaultLimits(), RunOptions{})
	if err == nil || rep == nil {
		t.Fatalf("expected a write error, got err=%v", err)
	}
	if rep.Create != 1 || rep.Failed != 1 || rep.Skipped != 1 || !rep.Stopped {
		t.Errorf("report = %+v", rep)
	}
	// Retry after the cause is fixed: the first row is unchanged, the rest are created.
	h.failOn = ""
	rep, err = Run(context.Background(), s, parsedOf(t, s, rows), DefaultLimits(), RunOptions{})
	if err != nil || rep.Unchanged != 1 || rep.Create != 2 {
		t.Errorf("retry: err=%v report=%+v", err, rep)
	}
}

func TestRun_ErrorCapAndPreviewCap(t *testing.T) {
	h := newFakeHandler()
	s := testSchema(h)
	var rows [][]any
	for i := 0; i < 30; i++ {
		rows = append(rows, []any{"C" + string(rune('A'+i%26)) + string(rune('a'+i/26)), "n", "BAD"})
	}
	lim := DefaultLimits()
	lim.MaxErrorsStored, lim.PreviewRows = 10, 5
	rep, _ := Run(context.Background(), s, parsedOf(t, s, rows), lim, RunOptions{DryRun: true})
	if len(rep.Errors) != 10 || !rep.ErrorsTruncated || len(rep.Rows) != 5 || rep.Invalid != 30 {
		t.Errorf("caps: errors=%d truncated=%v rows=%d invalid=%d", len(rep.Errors), rep.ErrorsTruncated, len(rep.Rows), rep.Invalid)
	}
}

func TestRun_ContextCancelledBeforeWrites(t *testing.T) {
	h := newFakeHandler()
	s := testSchema(h)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, s, parsedOf(t, s, [][]any{{"T-01", "a", "ALPHA"}}), DefaultLimits(), RunOptions{}); err == nil {
		t.Fatal("expected context error")
	}
	if len(h.items) != 0 {
		t.Fatal("wrote after cancel")
	}
}

type batchInspectHandler struct {
	*fakeHandler
	seenBatch []int
}

func (b *batchInspectHandler) Validate(ctx context.Context, r Row, found bool) []CellError {
	if len(b.seenBatch) == 0 {
		for _, br := range BatchRows(ctx) {
			b.seenBatch = append(b.seenBatch, br.Num)
		}
	}
	return b.fakeHandler.Validate(ctx, r, found)
}

func TestRun_BatchRowsProvidedToValidate(t *testing.T) {
	h := &batchInspectHandler{fakeHandler: newFakeHandler()}
	s := testSchema(h)
	p := parsedOf(t, s, [][]any{
		{"T-01", "First", "ALPHA"},
		{"T-02", "Bad Enum", "INVALID"},
		{"T-03", "Third", "BETA"},
	})
	rep, err := Run(context.Background(), s, p, DefaultLimits(), RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Create != 2 || rep.Invalid != 1 {
		t.Fatalf("report = %+v", rep)
	}
	if len(h.seenBatch) != 2 || h.seenBatch[0] != 2 || h.seenBatch[1] != 4 {
		t.Fatalf("BatchRows = %v, want [2 4]", h.seenBatch)
	}
}

func TestNaturalKey_OptionalBlankKeyColumn(t *testing.T) {
	s := testSchema(newFakeHandler())
	s.KeyColumns = []string{"code", "note"}

	keyBlank, dispBlank := naturalKey(s, Row{Values: map[string]any{"code": "R-01"}})
	if strings.Contains(dispBlank, "<nil>") || dispBlank != "R-01" {
		t.Fatalf("display for blank optional key = %q, want %q", dispBlank, "R-01")
	}
	if keyBlank != "r-01\x1f" {
		t.Fatalf("positional key for blank optional key = %q, want %q", keyBlank, "r-01\x1f")
	}

	keyFilled, dispFilled := naturalKey(s, Row{Values: map[string]any{"code": "R-01", "note": "Cabang A"}})
	if dispFilled != "R-01 / Cabang A" || keyFilled == keyBlank {
		t.Fatalf("filled composite key = (%q, %q)", keyFilled, dispFilled)
	}
}

type postCommitHandler struct {
	*fakeHandler
	afterCalls [][]Row
	afterErr   error
}

func (p *postCommitHandler) AfterCommit(_ context.Context, applied []Row) error {
	cp := make([]Row, len(applied))
	copy(cp, applied)
	p.afterCalls = append(p.afterCalls, cp)
	return p.afterErr
}

func TestRun_PostCommitHandlerLifecycle(t *testing.T) {
	// 1. DryRun does NOT invoke AfterCommit.
	h := &postCommitHandler{fakeHandler: newFakeHandler()}
	s := testSchema(h)
	rows := [][]any{{"T-01", "One", "ALPHA"}, {"T-02", "Two", "BETA"}}
	if _, err := Run(context.Background(), s, parsedOf(t, s, rows), DefaultLimits(), RunOptions{DryRun: true}); err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if len(h.afterCalls) != 0 {
		t.Fatalf("AfterCommit called on dry-run: %d times", len(h.afterCalls))
	}

	// 2. Commit passes Create rows, then Update + Unchanged rows.
	if _, err := Run(context.Background(), s, parsedOf(t, s, rows), DefaultLimits(), RunOptions{}); err != nil {
		t.Fatalf("commit 1 failed: %v", err)
	}
	if len(h.afterCalls) != 1 || len(h.afterCalls[0]) != 2 {
		t.Fatalf("commit 1 AfterCommit calls = %+v", h.afterCalls)
	}
	rows[0][1] = "One updated"
	rep, err := Run(context.Background(), s, parsedOf(t, s, rows), DefaultLimits(), RunOptions{})
	if err != nil {
		t.Fatalf("commit 2 failed: %v", err)
	}
	if rep.Update != 1 || rep.Unchanged != 1 || len(h.afterCalls) != 2 || len(h.afterCalls[1]) != 2 {
		t.Fatalf("commit 2 rep=%+v afterCalls=%+v", rep, h.afterCalls)
	}

	// 3. Write failure skips AfterCommit.
	hFail := &postCommitHandler{fakeHandler: newFakeHandler()}
	hFail.failOn = "t-02"
	sFail := testSchema(hFail)
	if _, err := Run(context.Background(), sFail, parsedOf(t, sFail, rows), DefaultLimits(), RunOptions{}); err == nil {
		t.Fatal("expected row write failure")
	}
	if len(hFail.afterCalls) != 0 {
		t.Fatalf("AfterCommit should not run on partial row failure, got %d", len(hFail.afterCalls))
	}

	// 4. AfterCommit error marks Stopped, records ROW_FAILED at Row 0, and returns error.
	hErr := &postCommitHandler{fakeHandler: newFakeHandler(), afterErr: errors.New("recompute boom")}
	sErr := testSchema(hErr)
	repErr, err := Run(context.Background(), sErr, parsedOf(t, sErr, rows), DefaultLimits(), RunOptions{})
	if err == nil || !repErr.Stopped || len(repErr.Errors) == 0 || repErr.Errors[0].Code != CodeRowFailed || repErr.Errors[0].Row != 0 {
		t.Fatalf("AfterCommit error handling unexpected: err=%v rep=%+v", err, repErr)
	}
}

func TestRun_ReportSlicesNeverSerializeAsNull(t *testing.T) {
	h := newFakeHandler()
	s := testSchema(h)
	rows := [][]any{{"T-01", "Valid Row", "ALPHA"}}

	for _, dry := range []bool{true, false} {
		rep, err := Run(context.Background(), s, parsedOf(t, s, rows), DefaultLimits(), RunOptions{DryRun: dry})
		if err != nil {
			t.Fatalf("Run(dry=%v): %v", dry, err)
		}
		b, err := json.Marshal(rep)
		if err != nil {
			t.Fatalf("Marshal(dry=%v): %v", dry, err)
		}
		raw := string(b)
		if !strings.Contains(raw, `"errors":[]`) {
			t.Fatalf("dry=%v JSON missing empty errors array: %s", dry, raw)
		}
		if strings.Contains(raw, `"errors":null`) || strings.Contains(raw, `"rows":null`) {
			t.Fatalf("dry=%v JSON contains null slice: %s", dry, raw)
		}
	}
}
