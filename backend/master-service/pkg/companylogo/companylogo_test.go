package companylogo

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// 1x1 transparent PNG
var tinyPNG = mustDecode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")

func mustDecode(s string) []byte {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

func TestParseDataURL(t *testing.T) {
	jpegBytes := append([]byte{0xff, 0xd8, 0xff, 0xe0}, bytes.Repeat([]byte{0}, 16)...)
	tests := []struct {
		name     string
		in       string
		wantMime string
		wantErr  error
	}{
		{name: "png", in: "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG), wantMime: "image/png"},
		{name: "jpeg", in: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpegBytes), wantMime: "image/jpeg"},
		{name: "jpg alias", in: "data:image/jpg;base64," + base64.StdEncoding.EncodeToString(jpegBytes), wantMime: "image/jpeg"},
		{name: "svg rejected", in: "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte("<svg/>")), wantErr: ErrInvalid},
		{name: "declared png but jpeg bytes", in: "data:image/png;base64," + base64.StdEncoding.EncodeToString(jpegBytes), wantMime: "image/jpeg"},
		{name: "not a data url", in: "image/png;base64,AAAA", wantErr: ErrInvalid},
		{name: "not base64", in: "data:image/png;base64,%%%", wantErr: ErrInvalid},
		{name: "text bytes", in: "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("hello")), wantErr: ErrInvalid},
		{name: "too large", in: "data:image/png;base64," + base64.StdEncoding.EncodeToString(append(tinyPNG, make([]byte, MaxBytes)...)), wantErr: ErrTooLarge},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mime, data, err := ParseDataURL(tc.in)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if mime != tc.wantMime {
				t.Fatalf("mime = %q, want %q", mime, tc.wantMime)
			}
			if len(data) == 0 {
				t.Fatal("empty data")
			}
		})
	}
}

func TestValidateRejectsEmptyAndOversize(t *testing.T) {
	if _, err := Validate(nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty: err = %v", err)
	}
	big := append(append([]byte{}, tinyPNG...), make([]byte, MaxBytes)...)
	if _, err := Validate(big); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize: err = %v", err)
	}
	if !strings.Contains(ErrTooLarge.Error(), "512 KB") {
		t.Fatalf("size message = %q", ErrTooLarge.Error())
	}
}
