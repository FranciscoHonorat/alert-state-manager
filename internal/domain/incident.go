package domain

type IncidentStatus string

const (
	IncidentStatusOpen         IncidentStatus = "OPEN"
	IncidentStatusAcknowledged IncidentStatus = "ACKED"
	IncidentStatusResolved     IncidentStatus = "RESOLVED"
)

func NewIncidentStatus(status string) (IncidentStatus, error) {
	switch status {
	case string(IncidentStatusOpen):
		return IncidentStatusOpen, nil
	case string(IncidentStatusAcknowledged):
		return IncidentStatusAcknowledged, nil
	case string(IncidentStatusResolved):
		return IncidentStatusResolved, nil
	default:
		return "", ErrInvalidIncidentStatus
	}
}

func (s IncidentStatus) CanTransitionTo(next IncidentStatus) bool {
	switch s {
	case IncidentStatusOpen:
		return next == IncidentStatusAcknowledged || next == IncidentStatusResolved
	case IncidentStatusAcknowledged:
		return next == IncidentStatusResolved
	case IncidentStatusResolved:
		return false
	default:
		return false
	}
}

func (s IncidentStatus) IsActive() bool {
	return s == IncidentStatusOpen || s == IncidentStatusAcknowledged
}
