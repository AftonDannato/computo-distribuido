package main

import (
	"context"
	"html/template"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	proto_gen "github.com/AftonDannato/computo-distribuido/proto_gen"
	"github.com/AftonDannato/computo-distribuido/proto_gen/telemetry"
	"github.com/AftonDannato/computo-distribuido/proto_gen/transport"
	"google.golang.org/grpc"
)

type Event struct {
	ID        int
	Origen    string
	Tipo      string
	Severidad string
	Fecha     time.Time
	Atendido  bool
}

type Alert struct {
	ID        int
	EventoID  int
	Regla     string
	Severidad string
	Fecha     time.Time
}

type Incident struct {
	ID            int
	AlertaID      int
	Descripcion   string
	Estado        string
	FechaCreacion time.Time
	FechaCierre   *time.Time
}

type DashboardData struct {
	Eventos    []Event
	Alertas    []Alert
	Incidentes []Incident
}

var eventsClient proto_gen.EventsServiceClient
var detectionClient proto_gen.DetectionServiceClient
var incidentsClient proto_gen.IncidentsServiceClient

func heartbeatHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("frontend alive"))
}

func eventFromProto(event *proto_gen.Event) Event {
	return Event{
		ID:        int(event.Id),
		Origen:    event.Origen,
		Tipo:      event.Tipo,
		Severidad: event.Severidad,
		Fecha:     event.Fecha.AsTime(),
		Atendido:  event.Atendido,
	}
}

func alertFromProto(alert *proto_gen.Alert) Alert {
	return Alert{
		ID:        int(alert.Id),
		EventoID:  int(alert.EventoId),
		Regla:     alert.Regla,
		Severidad: alert.Severidad,
		Fecha:     alert.Fecha.AsTime(),
	}
}

func incidentFromProto(incident *proto_gen.Incident) Incident {
	var fechaCierre *time.Time

	if incident.FechaCierre != nil {
		fecha := incident.FechaCierre.AsTime()
		fechaCierre = &fecha
	}

	return Incident{
		ID:            int(incident.Id),
		AlertaID:      int(incident.AlertaId),
		Descripcion:   incident.Descripcion,
		Estado:        incident.Estado,
		FechaCreacion: incident.FechaCreacion.AsTime(),
		FechaCierre:   fechaCierre,
	}
}

func getAllEvents(ctx context.Context) ([]Event, error) {
	response, err := eventsClient.GetAllEvents(ctx, &proto_gen.GetAllEventsRequest{})
	if err != nil {
		return nil, err
	}

	events := make([]Event, 0, len(response.Events))

	for _, event := range response.Events {
		events = append(events, eventFromProto(event))
	}

	return events, nil
}

func getCriticalEvents(ctx context.Context) ([]Event, error) {
	response, err := eventsClient.GetCriticalEvents(ctx, &proto_gen.GetCriticalEventsRequest{})
	if err != nil {
		return nil, err
	}

	events := make([]Event, 0, len(response.Events))

	for _, event := range response.Events {
		events = append(events, eventFromProto(event))
	}

	return events, nil
}

func getAllAlerts(ctx context.Context) ([]Alert, error) {
	response, err := detectionClient.GetAllAlerts(ctx, &proto_gen.GetAllAlertsRequest{})
	if err != nil {
		return nil, err
	}

	alerts := make([]Alert, 0, len(response.Alerts))

	for _, alert := range response.Alerts {
		alerts = append(alerts, alertFromProto(alert))
	}

	return alerts, nil
}

func getCriticalAlerts(ctx context.Context) ([]Alert, error) {
	response, err := detectionClient.GetCriticalAlerts(ctx, &proto_gen.GetCriticalAlertsRequest{})
	if err != nil {
		return nil, err
	}

	alerts := make([]Alert, 0, len(response.Alerts))

	for _, alert := range response.Alerts {
		alerts = append(alerts, alertFromProto(alert))
	}

	return alerts, nil
}

func getAllIncidents(ctx context.Context) ([]Incident, error) {
	response, err := incidentsClient.GetAllIncidents(ctx, &proto_gen.GetAllIncidentsRequest{})
	if err != nil {
		return nil, err
	}

	incidents := make([]Incident, 0, len(response.Incidents))

	for _, incident := range response.Incidents {
		incidents = append(incidents, incidentFromProto(incident))
	}

	return incidents, nil
}

func getOpenIncidents(ctx context.Context) ([]Incident, error) {
	response, err := incidentsClient.GetOpenIncidents(ctx, &proto_gen.GetOpenIncidentsRequest{})
	if err != nil {
		return nil, err
	}

	incidents := make([]Incident, 0, len(response.Incidents))

	for _, incident := range response.Incidents {
		incidents = append(incidents, incidentFromProto(incident))
	}

	return incidents, nil
}
func indexHandler(w http.ResponseWriter, r *http.Request) {
	var eventos []Event
	var alertas []Alert
	var incidentes []Incident
	var err error

	switch r.URL.Query().Get("events") {
	case "critical":
		eventos, err = getCriticalEvents(r.Context())
	default:
		eventos, err = getAllEvents(r.Context())
	}

	if err != nil {
		http.Error(w, "Error al obtener eventos", http.StatusInternalServerError)
		return
	}

	switch r.URL.Query().Get("alerts") {
	case "critical":
		alertas, err = getCriticalAlerts(r.Context())
	default:
		alertas, err = getAllAlerts(r.Context())
	}

	if err != nil {
		http.Error(w, "Error al obtener alertas", http.StatusInternalServerError)
		return
	}

	switch r.URL.Query().Get("incidents") {
	case "open":
		incidentes, err = getOpenIncidents(r.Context())
	default:
		incidentes, err = getAllIncidents(r.Context())
	}

	if err != nil {
		http.Error(w, "Error al obtener incidentes", http.StatusInternalServerError)
		return
	}

	data := DashboardData{
		Eventos:    eventos,
		Alertas:    alertas,
		Incidentes: incidentes,
	}

	tmpl, err := template.ParseFiles("index.html")
	if err != nil {
		http.Error(w, "Error al cargar el dashboard", http.StatusInternalServerError)
		return
	}

	if err := tmpl.Execute(w, data); err != nil {
		http.Error(w, "Error al generar el dashboard", http.StatusInternalServerError)
	}
}

func postHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Datos inválidos", http.StatusBadRequest)
		return
	}

	switch r.FormValue("accion") {
	case "evento":
		_, err := eventsClient.CreateEvent(r.Context(),
			&proto_gen.CreateEventRequest{
				Origen:    r.FormValue("origen"),
				Tipo:      r.FormValue("tipo"),
				Severidad: r.FormValue("severidad"),
			},
		)

		if err != nil {
			http.Error(w, "Error al crear el evento", http.StatusInternalServerError)
			return
		}
	case "alerta":
		eventoID, err := strconv.Atoi(r.FormValue("evento_id"))
		if err != nil {
			http.Error(w, "Evento ID inválido", http.StatusBadRequest)
			return
		}

		_, err = detectionClient.CreateAlert(r.Context(),
			&proto_gen.CreateAlertRequest{
				EventoId: int32(eventoID),
				Regla:    r.FormValue("regla"),
			},
		)

		if err != nil {
			http.Error(w, "Error al crear la alerta", http.StatusInternalServerError)
			return
		}

	case "incidente":
		alertaID, err := strconv.Atoi(r.FormValue("alerta_id"))
		if err != nil {
			http.Error(w, "Alerta ID inválido", http.StatusBadRequest)
			return
		}

		_, err = incidentsClient.CreateIncident(r.Context(),
			&proto_gen.CreateIncidentRequest{
				AlertaId:    int32(alertaID),
				Descripcion: r.FormValue("descripcion"),
			},
		)
		if err != nil {
			http.Error(w, "Error al crear el incidente", http.StatusInternalServerError)
			return
		}

	case "cerrar_incidente":
		incidenteID, err := strconv.Atoi(r.FormValue("incidente_id"))
		if err != nil {
			http.Error(w, "Incidente ID inválido", http.StatusBadRequest)
			return
		}

		_, err = incidentsClient.CloseIncident(
			r.Context(),
			&proto_gen.CloseIncidentRequest{
				Id: int32(incidenteID),
			},
		)

		if err != nil {
			http.Error(w, "Error al cerrar el incidente", http.StatusInternalServerError)
			return
		}

	default:
		http.Error(w, "Acción inválida", http.StatusBadRequest)
		return
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func main() {
	shutdownTelemetry, telemetryErr := telemetry.Init(context.Background(), "frontend")
	if telemetryErr != nil {
		log.Fatal(telemetryErr)
	}
	defer shutdownTelemetry()
	gatewayURL := os.Getenv("GATEWAY_URL")

	if gatewayURL == "" {
		gatewayURL = "gateway:50051"
	}

	tlsCredentials, err := transport.Client(os.Getenv("GRPC_TLS_DIR"), "gateway")
	if err != nil {
		log.Fatal(err)
	}
	conn, err := grpc.NewClient(gatewayURL, grpc.WithTransportCredentials(tlsCredentials), grpc.WithUnaryInterceptor(telemetry.UnaryClient))

	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	eventsClient = proto_gen.NewEventsServiceClient(conn)
	detectionClient = proto_gen.NewDetectionServiceClient(conn)
	incidentsClient = proto_gen.NewIncidentsServiceClient(conn)

	router := http.NewServeMux()

	router.HandleFunc("GET /heartbeat", heartbeatHandler)
	router.HandleFunc("GET /{$}", indexHandler)
	router.HandleFunc("POST /{$}", postHandler)

	log.Println("Frontend escuchando en http://localhost:8080")

	if err := http.ListenAndServe(":8080", router); err != nil {
		log.Fatal(err)
	}
}
