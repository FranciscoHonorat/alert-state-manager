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

func (s IncidentStatus) CanTransitionTo() []IncidentStatus {
	switch s {
	case IncidentStatusOpen:
		return []IncidentStatus{IncidentStatusAcknowledged, IncidentStatusResolved}
	case IncidentStatusAcknowledged:
		return []IncidentStatus{IncidentStatusResolved}
	case IncidentStatusResolved:
		return []IncidentStatus{}
	default:
		return []IncidentStatus{}
	}
}
