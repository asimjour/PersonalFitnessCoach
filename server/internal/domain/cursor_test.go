package domain

import (
	"errors"
	"testing"
	"time"
)

func TestCursorRoundTrip(t *testing.T) {
	t.Parallel()

	in := TimeIDCursor{
		Time: time.Date(2026, 4, 1, 12, 30, 0, 0, time.UTC),
		ID:   "00000000-0000-0000-0000-000000000001",
	}
	raw, err := EncodeCursor(in)
	if err != nil {
		t.Fatalf("EncodeCursor: %v", err)
	}
	var out TimeIDCursor
	if err := DecodeCursor(raw, &out); err != nil {
		t.Fatalf("DecodeCursor: %v", err)
	}
	if !out.Time.Equal(in.Time) || out.ID != in.ID {
		t.Fatalf("cursor mismatch: got %+v, want %+v", out, in)
	}

	if err := DecodeCursor("!!!not-base64!!!", &out); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for bad base64, got %v", err)
	}
	if err := DecodeCursor("bm90LWpzb24", &out); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for non-JSON payload, got %v", err)
	}
}

func TestNormalizeLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      int
		want    int
		wantErr bool
	}{
		{name: "zero uses default", in: 0, want: 50},
		{name: "within bounds", in: 25, want: 25},
		{name: "max allowed", in: 200, want: 200},
		{name: "negative rejected", in: -1, wantErr: true},
		{name: "above max rejected", in: 201, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := NormalizeLimit(tc.in, 50, 200)
			if tc.wantErr {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("expected ErrValidation, got %v", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("NormalizeLimit(%d) = (%d, %v), want (%d, nil)", tc.in, got, err, tc.want)
			}
		})
	}
}
