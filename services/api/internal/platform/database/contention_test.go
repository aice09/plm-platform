package database

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// LIN-11: a deadlock or serialization failure is a retryable error, never an internal 500.
func TestMapErrorMapsContentionToRetryLater(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want kernel.Code
	}{
		{"deadlock", &pgconn.PgError{Code: "40P01"}, kernel.CodeRetryLater},
		{"serialization failure", &pgconn.PgError{Code: "40001"}, kernel.CodeRetryLater},
		{"wrapped deadlock", fmt.Errorf("lock project: %w", &pgconn.PgError{Code: "40P01"}), kernel.CodeRetryLater},
		{"unique violation is still a conflict", &pgconn.PgError{Code: "23505"}, kernel.CodeConflict},
		{"other errors stay internal", errors.New("connection reset"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := kernel.CodeOf(MapError(tt.err, "approval"))
			if got != tt.want {
				t.Fatalf("MapError code = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMapContentionLeavesOtherErrorsUnchanged(t *testing.T) {
	other := &pgconn.PgError{Code: "42P01"}
	if got := MapContention(other, "request"); got != error(other) {
		t.Fatalf("MapContention changed a non-contention error: %v", got)
	}
	if got := kernel.CodeOf(MapContention(&pgconn.PgError{Code: "40P01"}, "request")); got != kernel.CodeRetryLater {
		t.Fatalf("MapContention(40P01) code = %q, want %q", got, kernel.CodeRetryLater)
	}
}
