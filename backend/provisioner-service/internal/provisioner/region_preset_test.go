package provisioner

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRegionPresetValidation(t *testing.T) {
	cases := []struct {
		in   string
		want string // normalized value; "" = rejected
	}{
		{"", RegionPresetNone},
		{"  ", RegionPresetNone},
		{"none", RegionPresetNone},
		{"domestic", RegionPresetDomestic},
		{"international", RegionPresetInternational},
		{"mixed", RegionPresetMixed},
		{" mixed ", RegionPresetMixed},
		{"Domestic", ""},
		{"MIXED", ""},
		{"both", ""},
		{"--local", ""},
		{"domestic;id", ""},
		{"domestic\n", RegionPresetDomestic}, // trimmed
		{"domestic\nmixed", ""},
	}
	for _, c := range cases {
		r := validRequest("bai")
		r.RegionPreset = c.in
		r.Normalize()
		verr := ValidateFormat(&r)
		if c.want == "" {
			if verr == nil || verr.Fields["region_preset"] == "" {
				t.Errorf("region_preset %q accepted", c.in)
			}
			continue
		}
		if verr != nil {
			t.Errorf("region_preset %q rejected: %v", c.in, verr.Fields)
		}
		if r.RegionPreset != c.want {
			t.Errorf("region_preset %q normalized to %q, want %q", c.in, r.RegionPreset, c.want)
		}
	}
}

func TestScriptArgsRegionPreset(t *testing.T) {
	base := func(preset string) *Job {
		return &Job{Slug: "bai", ClientName: "PT Bai", Mode: "local", AdminEmail: "a@b.co", ProvisionEmail: true, RegionPreset: preset}
	}
	want := []string{"--progress", "--local", "--admin-email", "a@b.co", "--empty-data",
		"--region-preset", "mixed", "--", "bai", "PT Bai"}
	if got := ScriptArgs(base("mixed")); !reflect.DeepEqual(got, want) {
		t.Fatalf("args =\n%q\nwant\n%q", got, want)
	}
	for _, p := range []string{RegionPresetDomestic, RegionPresetInternational} {
		got := ScriptArgs(base(p))
		i := indexOf(got, "--region-preset")
		if i < 0 || i+1 >= len(got) || got[i+1] != p || i > indexOf(got, "--") {
			t.Errorf("preset %s: args = %q", p, got)
		}
	}
	// none, empty (job stored before the field) and an unknown value (should
	// never get past validation) pass nothing: the script default is none.
	for _, p := range []string{RegionPresetNone, "", "bogus"} {
		if got := ScriptArgs(base(p)); contains(got, "--region-preset") {
			t.Errorf("preset %q: args contain --region-preset: %q", p, got)
		}
	}
}

func TestJobStoresRegionPreset(t *testing.T) {
	f := newFixture(t, "")
	req := validRequest("echoregions")
	req.RegionPreset = "international"
	job, err := f.m.Create(req)
	if err != nil {
		t.Fatal(err)
	}
	if job.RegionPreset != RegionPresetInternational {
		t.Fatalf("job region_preset = %q", job.RegionPreset)
	}
	if done := waitFor(t, f.m, job.ID, terminal); done.Status != JobSucceeded {
		t.Fatalf("status = %s %v", done.Status, done.Error)
	}
	evs, _, _, _ := f.m.EventsAfter(job.ID, 0)
	var argv []string
	for _, ev := range evs {
		var ld LogData
		if ev.Type == EventLog && json.Unmarshal(ev.Data, &ld) == nil && strings.HasPrefix(ld.Line, "ARGS:") {
			if err := json.Unmarshal([]byte(strings.TrimPrefix(ld.Line, "ARGS:")), &argv); err != nil {
				t.Fatal(err)
			}
		}
	}
	i := indexOf(argv, "--region-preset")
	if i < 0 || i+1 >= len(argv) || argv[i+1] != "international" || i > indexOf(argv, "--") {
		t.Fatalf("script argv = %q", argv)
	}

	// Default: omitted means none, shown as "none" in the job.
	job, err = f.m.Create(validRequest("echodefault"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(job)
	if !strings.Contains(string(b), `"region_preset":"none"`) {
		t.Fatalf("job JSON lacks region_preset none: %s", b)
	}

	// A job stored before region_preset existed loads as none.
	old := Job{ID: newID(), Status: JobSucceeded, Slug: "oldjob", Mode: "local", AdminEmail: "a@b.co", CreatedBy: "u", Steps: initialSteps()}
	raw, _ := json.Marshal(old)
	raw = bytes.Replace(raw, []byte(`"region_preset":"",`), nil, 1)
	if bytes.Contains(raw, []byte(`"region_preset"`)) {
		t.Fatalf("setup: region_preset still in %s", raw)
	}
	dir := f.store.jobDir(old.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "job.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	jobs, errs := f.store.LoadJobs()
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	found := false
	for _, j := range jobs {
		if j.ID == old.ID {
			found = true
			if j.RegionPreset != RegionPresetNone {
				t.Fatalf("old job region_preset = %q", j.RegionPreset)
			}
		}
	}
	if !found {
		t.Fatal("old job not loaded (store layout changed?)")
	}
}

func TestCreateJobRejectsUnknownRegionPreset(t *testing.T) {
	f := newFixture(t, "")
	s := &Server{Manager: f.m, Token: "tok", Logger: quietLogger()}
	body := `{"client_name":"PT Bank","slug":"bai","mode":"local","admin_email":"cae@bai.co.id","created_by":"u1","region_preset":"global"}`
	req := httptest.NewRequest(http.MethodPost, "/jobs", strings.NewReader(body))
	req.Header.Set(TokenHeader, "tok")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body %s", w.Code, w.Body.String())
	}
	var eb struct {
		Data struct {
			Fields map[string]string `json:"fields"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &eb); err != nil || eb.Data.Fields["region_preset"] == "" {
		t.Fatalf("body = %s", w.Body.String())
	}
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}
