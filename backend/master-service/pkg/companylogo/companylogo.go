// Package companylogo validates a company logo before it is stored in the
// company row. Only PNG and JPEG are accepted: both can be embedded in the
// LHA .docx cover page (audit-service) and shown in the browser.
package companylogo

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// MaxBytes is the largest decoded logo accepted (512 KiB). The site generator
// and the provisioner enforce the same limit.
const MaxBytes = 512 << 10

var (
	// ErrInvalid means the bytes are not a PNG or JPEG image.
	ErrInvalid = errors.New("logo must be a PNG or JPEG image")
	// ErrTooLarge means the decoded image is above MaxBytes.
	ErrTooLarge = fmt.Errorf("logo must be at most %d KB", MaxBytes>>10)
)

var pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// Detect returns the MIME type of PNG or JPEG data, judged by its magic bytes
// (never by the client's declared type).
func Detect(data []byte) (string, error) {
	switch {
	case bytes.HasPrefix(data, pngMagic):
		return "image/png", nil
	case len(data) > 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return "image/jpeg", nil
	}
	return "", ErrInvalid
}

// Validate checks the size and the image type of decoded logo bytes.
func Validate(data []byte) (string, error) {
	if len(data) == 0 {
		return "", ErrInvalid
	}
	if len(data) > MaxBytes {
		return "", ErrTooLarge
	}
	return Detect(data)
}

// ParseDataURL decodes "data:image/png;base64,..." (or image/jpeg) and
// validates the result. The stored MIME type comes from the bytes, not from
// the declared header, so a mislabelled file is stored under its real type.
func ParseDataURL(s string) (string, []byte, error) {
	s = strings.TrimSpace(s)
	const prefix = "data:"
	if !strings.HasPrefix(s, prefix) {
		return "", nil, ErrInvalid
	}
	header, payload, ok := strings.Cut(s[len(prefix):], ",")
	if !ok || !strings.HasSuffix(header, ";base64") {
		return "", nil, ErrInvalid
	}
	declared := strings.TrimSuffix(header, ";base64")
	if declared != "image/png" && declared != "image/jpeg" && declared != "image/jpg" {
		return "", nil, ErrInvalid
	}
	// Reject before decoding: base64 is 4/3 of the decoded size
	if len(payload) > MaxBytes*4/3+4 {
		return "", nil, ErrTooLarge
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", nil, ErrInvalid
	}
	mime, err := Validate(data)
	if err != nil {
		return "", nil, err
	}
	return mime, data, nil
}
