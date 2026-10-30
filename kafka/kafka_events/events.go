package kafkaevents

import "time"

const (
	TopicEventCreated    = "events.created"
	TopicAlertCreated    = "alerts.created"
	TopicIncidentCreated = "incidents.created"

	GroupDetection = "detection-service"
	GroupIncidents = "incidents-service"
)

type EventCreated struct {
	MessageID string    `json:"message_id"`
	ID        int       `json:"id"`
	Origen    string    `json:"origen"`
	Tipo      string    `json:"tipo"`
	Severidad string    `json:"severidad"`
	Fecha     time.Time `json:"fecha"`
}

type AlertCreated struct {
	MessageID string    `json:"message_id"`
	ID        int       `json:"id"`
	EventoID  int       `json:"evento_id"`
	Regla     string    `json:"regla"`
	Severidad string    `json:"severidad"`
	Fecha     time.Time `json:"fecha"`
}

type IncidentCreated struct {
	MessageID     string    `json:"message_id"`
	ID            int       `json:"id"`
	AlertaID      int       `json:"alerta_id"`
	Descripcion   string    `json:"descripcion"`
	Estado        string    `json:"estado"`
	FechaCreacion time.Time `json:"fecha_creacion"`
}
