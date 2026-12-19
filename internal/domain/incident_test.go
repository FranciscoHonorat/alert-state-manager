package domain_test

import (
	"testing"

	"github.com/FranciscoHonorat/alert-state-manager/internal/domain"
)

func TestIncident(t *testing.T) {
	t.Run("incident status can transition to", func(t *testing.T) {
		testCases := []struct {
			name     string
			status   string
			expected []string
			wantErr  bool
		}{
			{
				name:     "OPEN",
				status:   "OPEN",
				expected: []string{"ACKED", "RESOLVED"},
				wantErr:  false,
			},
			{
				name:     "ACKED",
				status:   "ACKED",
				expected: []string{"RESOLVED"},
				wantErr:  false,
			},
			{
				name:     "RESOLVED",
				status:   "RESOLVED",
				expected: []string{},
				wantErr:  false,
			},
			{
				name:     "invalid status",
				status:   "invalid",
				expected: nil,
				wantErr:  true,
			},
		}
		for _, tt := range testCases {
			t.Run(tt.name, func(t *testing.T) {
				status, err := domain.NewIncidentStatus(tt.status)
				if (err != nil) != tt.wantErr {
					t.Errorf("NewIncidentStatus() error = %v, wantErr %v", err, tt.wantErr)
					return
				}
				if err == nil {
					transitions := status.CanTransitionTo()
					var transitionStrings []string
					for _, s := range transitions {
						transitionStrings = append(transitionStrings, string(s))
					}
					if len(transitionStrings) != len(tt.expected) {
						t.Errorf("CanTransitionTo() = %v, expected %v", transitionStrings, tt.expected)
						return
					}
					for i, v := range transitionStrings {
						if v != tt.expected[i] {
							t.Errorf("CanTransitionTo() = %v, expected %v", transitionStrings, tt.expected)
							return
						}
					}
				}
			})
		}
	})
}
