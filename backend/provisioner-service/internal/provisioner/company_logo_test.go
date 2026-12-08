package provisioner

import (
	"encoding/base64"
	"slices"
	"strings"
	"testing"
)

var testPNG = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}

func pngDataURL(data []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
}

func TestDecodeCompanyLogo(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0, 0}
	tests := []struct {
		name string
		in   string
		ok   bool
	}{
		{name: "png", in: pngDataURL(testPNG), ok: true},
		{name: "jpeg", in: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg), ok: true},
		{name: "svg", in: "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte("<svg/>"))},
		{name: "plain text as png", in: pngDataURL([]byte("hello"))},
		{name: "no data prefix", in: "image/png;base64,AAAA"},
		{name: "not base64", in: "data:image/png;base64,%%%"},
		{name: "too large", in: pngDataURL(append(append([]byte{}, testPNG...), make([]byte, CompanyLogoMaxBytes)...))},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data, err := decodeCompanyLogo(tc.in)
			if tc.ok != (err == nil) {
				t.Fatalf("err = %v, want ok=%v", err, tc.ok)
			}
			if tc.ok && len(data) == 0 {
				t.Fatal("empty data")
			}
		})
	}
}

func TestValidateFormatCompanyLogo(t *testing.T) {
	base := func() *CreateRequest {
		r := &CreateRequest{
			Slug: "acme", ClientName: "Acme Corp", Mode: "local", AdminEmail: "admin@acme.test",
			CreatedBy: "u1", CompanyName: "PT Acme", CompanyType: "holding", CompanyLogo: pngDataURL(testPNG),
		}
		return r
	}
	if verr := ValidateFormat(base()); verr != nil {
		t.Fatalf("valid logo rejected: %v", verr)
	}

	noName := base()
	noName.CompanyName, noName.CompanyType = "", ""
	if verr := ValidateFormat(noName); verr == nil || !strings.Contains(verr.Error(), "company_logo") {
		t.Fatalf("logo without company_name: err = %v", verr)
	}

	badType := base()
	badType.CompanyLogo = "data:image/gif;base64,R0lGOD"
	if verr := ValidateFormat(badType); verr == nil || verr.Fields["company_logo"] == "" {
		t.Fatalf("gif accepted: %v", verr)
	}
}

func TestScriptArgsCompanyLogo(t *testing.T) {
	j := &Job{Slug: "acme", ClientName: "Acme Corp", Mode: "local", AdminEmail: "a@b.test",
		CompanyName: "PT Acme", CompanyType: "holding", ProvisionEmail: false}
	if args := ScriptArgs(j); slices.Contains(args, "--company-logo") {
		t.Fatalf("no logo path expected: %v", args)
	}
	j.HasCompanyLogo = true
	j.CompanyLogoPath = "/data/jobs/x/company-logo"
	args := ScriptArgs(j)
	i := slices.Index(args, "--company-logo")
	if i < 0 || args[i+1] != "/data/jobs/x/company-logo" {
		t.Fatalf("logo path missing: %v", args)
	}
	if sep := slices.Index(args, "--"); sep < i {
		t.Fatalf("--company-logo must come before the positionals: %v", args)
	}
}
