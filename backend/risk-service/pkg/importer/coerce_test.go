package importer

import (
	"testing"
	"time"
)

func TestParseNumber(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"1234.5", 1234.5, true},
		{"12,5", 12.5, true},
		{"1.234,56", 1234.56, true},
		{"1,234.56", 1234.56, true},
		{"1.234.567", 1234567, true},
		{"1,234,567", 1234567, true},
		{"15%", 0.15, true},
		{"-3", -3, true},
		{"1e3", 1000, true},
		{" 7 ", 7, true},
		{"abc", 0, false},
		{"1.2.3,4.5", 0, false},
		{"NaN", 0, false},
		{"Inf", 0, false},
		{"0x10", 0, false},
		{"--1", 0, false},
	}
	for _, c := range cases {
		got, err := parseNumber(c.in)
		if (err == nil) != c.ok {
			t.Errorf("parseNumber(%q) err=%v, want ok=%v", c.in, err, c.ok)
			continue
		}
		if c.ok && got != c.want {
			t.Errorf("parseNumber(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestCoerceByType(t *testing.T) {
	str := &Column{Key: "s", Type: TypeString, MaxLen: 5}
	enum := &Column{Key: "e", Type: TypeEnum, Enum: []string{"Alpha", "BETA"}}
	integer := &Column{Key: "i", Type: TypeInt, Min: fptr(1), Max: fptr(10)}
	dec := &Column{Key: "d", Type: TypeDecimal, Min: fptr(0), Max: fptr(1)}
	boolean := &Column{Key: "b", Type: TypeBool}
	date := &Column{Key: "t", Type: TypeDate}

	type tc struct {
		name string
		col  *Column
		in   string
		want any
		code string // expected error code, "" = success
	}
	cases := []tc{
		{"string trims", str, "  abc ", "abc", ""},
		{"string too long", str, "abcdef", nil, CodeTooLong},
		{"string formula", str, "=1+1", nil, CodeFormulaLike},
		{"string at sign", str, "@SUM", nil, CodeFormulaLike},
		{"string control char", str, "a\x01b", nil, CodeInvalidChars},
		{"string excel error", str, "#REF!", nil, CodeExcelError},
		{"enum canonical case", enum, "alpha", "Alpha", ""},
		{"enum other", enum, "gamma", nil, CodeInvalidEnum},
		{"int ok", integer, "5", int64(5), ""},
		{"int float string", integer, "5.0", int64(5), ""},
		{"int fraction", integer, "5.5", nil, CodeInvalidNumber},
		{"int below min", integer, "0", nil, CodeOutOfRange},
		{"int above max", integer, "11", nil, CodeOutOfRange},
		{"decimal ok", dec, "0,25", 0.25, ""},
		{"decimal above max", dec, "1.5", nil, CodeOutOfRange},
		{"bool ya", boolean, "Ya", true, ""},
		{"bool 0", boolean, "0", false, ""},
		{"bool junk", boolean, "maybe", nil, CodeInvalidBool},
		{"date iso", date, "2026-01-31", time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), ""},
		{"date dmy", date, "31/01/2026", time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), ""},
		{"date serial", date, "46053", time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), ""},
		{"date tiny number", date, "2024", nil, CodeInvalidDate},
		{"date out of window", date, "1900-01-01", nil, CodeInvalidDate},
		{"date junk", date, "someday", nil, CodeInvalidDate},
	}
	for _, c := range cases {
		got, blank, err := coerce(c.col, c.in)
		if c.code != "" {
			if err == nil || err.Code != c.code {
				t.Errorf("%s: err=%v, want code %s", c.name, err, c.code)
			}
			continue
		}
		if err != nil || blank {
			t.Errorf("%s: unexpected err=%v blank=%v", c.name, err, blank)
			continue
		}
		if got != c.want {
			t.Errorf("%s: got %#v, want %#v", c.name, got, c.want)
		}
	}
	if _, blank, err := coerce(str, "   "); !blank || err != nil {
		t.Errorf("blank cell: blank=%v err=%v", blank, err)
	}
}

func TestNormalizeHeader(t *testing.T) {
	for _, in := range []string{"Kode Region *", "kode_region", "KODE-REGION", " Kode  Region"} {
		if got := NormalizeHeader(in); got != "koderegion" {
			t.Errorf("NormalizeHeader(%q) = %q", in, got)
		}
	}
}

func TestSchemaValidate(t *testing.T) {
	good := func() *Schema { return testSchema(newFakeHandler()) }
	if err := good().Validate(); err != nil {
		t.Fatalf("valid schema rejected: %v", err)
	}
	mut := map[string]func(*Schema){
		"viewer allowed":    func(s *Schema) { s.Roles = append(s.Roles, "viewer") },
		"no roles":          func(s *Schema) { s.Roles = nil },
		"no handler":        func(s *Schema) { s.Handler = nil },
		"unknown key col":   func(s *Schema) { s.KeyColumns = []string{"nope"} },
		"optional key col":  func(s *Schema) { s.KeyColumns = []string{"qty"} },
		"duplicate key":     func(s *Schema) { s.Columns[1].Key = "code" },
		"header collision":  func(s *Schema) { s.Columns[1].Header = "Kode" },
		"enum without vals": func(s *Schema) { s.Columns[2].Enum = nil },
		"bad type":          func(s *Schema) { s.Columns[3].Type = "weird" },
	}
	for name, m := range mut {
		s := good()
		m(s)
		if err := s.Validate(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}

	// Composite natural keys may mix required and optional columns as long as
	// at least one key column is required.
	composite := good()
	composite.KeyColumns = []string{"code", "qty"}
	if err := composite.Validate(); err != nil {
		t.Errorf("composite key mixing required and optional column should be valid: %v", err)
	}
}

func TestRegistry(t *testing.T) {
	r := NewRegistry()
	r.Register(testSchema(newFakeHandler()))
	if _, ok := r.Get("test.thing"); !ok {
		t.Fatal("registered schema not found")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("duplicate registration must panic")
		}
	}()
	r.Register(testSchema(newFakeHandler()))
}

func TestAllowedFor(t *testing.T) {
	s := testSchema(newFakeHandler())
	if !s.AllowedFor([]string{"viewer", " auditor "}) {
		t.Error("AUDITOR+VIEWER must be allowed (rights are the union of roles)")
	}
	if s.AllowedFor([]string{"VIEWER"}) || s.AllowedFor([]string{"AUDITEE"}) || s.AllowedFor(nil) {
		t.Error("VIEWER / AUDITEE / no role must not be allowed")
	}
}
