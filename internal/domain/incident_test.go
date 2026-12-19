package domain_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/FranciscoHonorat/alert-state-manager/internal/domain"
)

func TestIncident(t *testing.T) {
	t.Run("incident status", func(t *testing.T) {
		testCases := []struct {
			name    string
			input   string
			want    domain.IncidentStatus
			wantErr error
		}{
			{name: "valid status OPEN", input: "OPEN", want: domain.IncidentStatusOpen, wantErr: nil},
			{name: "valid status ACKED", input: "ACKED", want: domain.IncidentStatusAcknowledged, wantErr: nil},
			{name: "valid status RESOLVED", input: "RESOLVED", want: domain.IncidentStatusResolved, wantErr: nil},
			{name: "invalid status", input: "INVALID", want: "", wantErr: domain.ErrInvalidIncidentStatus},
			{name: "empty status", input: "", want: "", wantErr: domain.ErrInvalidIncidentStatus},
			{name: "lowercase status", input: "open", want: "", wantErr: domain.ErrInvalidIncidentStatus},
			{name: "mixed case status", input: "OpEn", want: "", wantErr: domain.ErrInvalidIncidentStatus},
			{name: "numeric status", input: "123", want: "", wantErr: domain.ErrInvalidIncidentStatus},
			{name: "special characters status", input: "!@#$%", want: "", wantErr: domain.ErrInvalidIncidentStatus},
			{name: "whitespace status", input: "   ", want: "", wantErr: domain.ErrInvalidIncidentStatus},
			{name: "unknown status", input: "UNKNOWN", wantErr: domain.ErrInvalidIncidentStatus},
		}
		for _, tt := range testCases {
			t.Run(tt.name, func(t *testing.T) {
				got, err := domain.NewIncidentStatus(tt.input)
				if tt.wantErr != nil {
					require.Error(t, err)
					assert.ErrorIs(t, tt.wantErr, err)
				} else {
					require.NoError(t, err)
					assert.Equal(t, tt.want, got)
				}
			})
		}
	})

	t.Run("incident status transition", func(t *testing.T) {
		testCases := []struct {
			name string
			from domain.IncidentStatus
			to   domain.IncidentStatus
			want bool
		}{
			// Transições válidas
			{name: "OPEN -> ACKED", from: domain.IncidentStatusOpen, to: domain.IncidentStatusAcknowledged, want: true},
			{name: "OPEN -> RESOLVED", from: domain.IncidentStatusOpen, to: domain.IncidentStatusResolved, want: true},
			{name: "ACKED -> RESOLVED", from: domain.IncidentStatusAcknowledged,
				to: domain.IncidentStatusResolved, want: true},

			// Transições proibidas (mesmo estado, retrocesso, reabertura)
			{name: "OPEN -> OPEN", from: domain.IncidentStatusOpen, to: domain.IncidentStatusOpen, want: false},
			{name: "ACKED -> OPEN", from: domain.IncidentStatusAcknowledged, to: domain.IncidentStatusOpen, want: false},
			{name: "ACKED -> ACKED", from: domain.IncidentStatusAcknowledged,
				to: domain.IncidentStatusAcknowledged, want: false},
			{name: "RESOLVED -> OPEN", from: domain.IncidentStatusResolved, to: domain.IncidentStatusOpen, want: false},
			{name: "RESOLVED -> ACKED", from: domain.IncidentStatusResolved, to: domain.IncidentStatusAcknowledged, want: false},
			{name: "RESOLVED -> RESOLVED", from: domain.IncidentStatusResolved,
				to: domain.IncidentStatusResolved, want: false},

			// Fail-closed com status inválido (origem e destino)
			{name: "empty -> OPEN", from: domain.IncidentStatus(""), to: domain.IncidentStatusOpen, want: false},
			{name: "OPEN -> invalid", from: domain.IncidentStatusOpen, to: domain.IncidentStatus("CLOSED"), want: false},
		}
		for _, tt := range testCases {
			t.Run(tt.name, func(t *testing.T) {
				got := tt.from.CanTransitionTo(tt.to)
				assert.Equal(t, tt.want, got)
			})
		}
	})
}
