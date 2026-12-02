package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AftonDannato/computo-distribuido/proto_gen/telemetry"
	"github.com/AftonDannato/computo-distribuido/proto_gen/transport"
	_ "github.com/lib/pq"
	"google.golang.org/grpc"

	"github.com/AftonDannato/computo-distribuido/incidents-backend/controllers"
	"github.com/AftonDannato/computo-distribuido/incidents-backend/models"
	kafkaevents "github.com/AftonDannato/computo-distribuido/kafka/kafka_events"
	"github.com/AftonDannato/computo-distribuido/kafka/kafkax"
	"github.com/AftonDannato/computo-distribuido/proto_gen"
)

// Función que responde si el backend está vivo
func heartbeatHandler(writer http.ResponseWriter, request *http.Request) {
	writer.WriteHeader(http.StatusOK)
	writer.Write([]byte("backend alive"))
}

var instanceID = "unknown"

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func registerWithConsul(consulAddr string) error {
	payload := map[string]any{
		"ID":      instanceID,
		"Name":    "incidents",
		"Address": instanceID, // resolvable via Docker's embedded DNS
		"Port":    50051,
		"Check": map[string]any{
			"HTTP":                           fmt.Sprintf("http://%s:8080/heartbeat", instanceID),
			"Interval":                       "5s",
			"Timeout":                        "2s",
			"DeregisterCriticalServiceAfter": "1m",
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	var lastErr error
	for attempt := 1; attempt <= 10; attempt++ {
		req, err := http.NewRequest(http.MethodPut, consulAddr+"/v1/agent/service/register", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				log.Printf("registered %s with Consul at %s", instanceID, consulAddr)
				return nil
			}
			lastErr = fmt.Errorf("consul returned status %d", resp.StatusCode)
		} else {
			lastErr = err
		}
		time.Sleep(time.Duration(attempt) * time.Second)
	}
	return fmt.Errorf("giving up registering with consul: %w", lastErr)
}

// deregisterFromConsul is called on shutdown so Consul (and therefore
// every gateway watching it) stops routing traffic here immediately,
// instead of waiting for DeregisterCriticalServiceAfter to time it out.
func deregisterFromConsul(consulAddr string) {
	req, err := http.NewRequest(http.MethodPut, consulAddr+"/v1/agent/service/deregister/"+instanceID, nil)
	if err != nil {
		log.Printf("failed to build deregister request: %v", err)
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("failed to deregister %s from consul: %v", instanceID, err)
		return
	}
	resp.Body.Close()
	log.Printf("deregistered %s from consul", instanceID)
}

func main() {
	shutdownTelemetry, telemetryErr := telemetry.Init(context.Background(), "incidents")
	if telemetryErr != nil {
		log.Fatal(telemetryErr)
	}
	defer shutdownTelemetry()
	dsn := os.Getenv("DATABASE_URL")

	// Esto se hace para que podamos correr el programa tanto con Go + Docker
	// separados, cómo con Go ya Dockerizado
	if dsn == "" {
		dsn = "host=localhost port=5432 user=postgres password=postgres dbname=security_monitor sslmode=disable"
	}

	if v := os.Getenv("INSTANCE_ID"); v != "" {
		instanceID = v
	}
	consulAddr := getEnv("CONSUL_HTTP_ADDR", "http://consul:8500")

	if err := registerWithConsul(consulAddr); err != nil {
		log.Printf("WARNING: %v", err)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	broker := os.Getenv("KAFKA_BROKER")
	if broker == "" {
		broker = "kafka:9092"
	}
	consumerCtx, consumerCancel := context.WithCancel(context.Background())
	defer consumerCancel()

	if err := kafkax.EnsureTopic(
		broker,

		kafkaevents.TopicIncidentCreated,
		3,
	); err != nil {
		log.Fatalf("Error al crear topic Kafka: %v", err)
	}

	incidentProducer := kafkax.NewWriter(
		[]string{broker},
		kafkaevents.TopicIncidentCreated,
	)
	defer incidentProducer.Close()

	incidentModel := models.NewIncidentModel(db)

	incidentController := controllers.NewIncidentController(incidentModel, incidentProducer)

	go func() {
		log.Println("Consumer Kafka de Incidents iniciado")

		if err := kafkax.Consume(
			consumerCtx,
			[]string{broker},
			kafkaevents.TopicAlertCreated,
			kafkaevents.GroupIncidents,
			incidentController.HandleAlertCreated,
		); err != nil {
			log.Printf("Error en consumer Kafka de Incidents: %v", err)
		}
	}()

	router := http.NewServeMux()
	router.HandleFunc("GET /heartbeat", heartbeatHandler)

	heartbeatSrv := &http.Server{Addr: ":8080", Handler: router}

	listener, err := net.Listen("tcp", ":50051")
	if err != nil {
		log.Fatal(err)
	}

	serverOptions := []grpc.ServerOption{grpc.UnaryInterceptor(telemetry.UnaryServer)}
	if dir := os.Getenv("GRPC_TLS_DIR"); dir != "" {
		tlsCredentials, err := transport.Server(dir)
		if err != nil {
			log.Fatal(err)
		}
		serverOptions = append(serverOptions, grpc.Creds(tlsCredentials))
	}
	grpcSrv := grpc.NewServer(serverOptions...)

	proto_gen.RegisterIncidentsServiceServer(grpcSrv, incidentController)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		log.Printf("shutting down %s", instanceID)
		deregisterFromConsul(consulAddr)

		consumerCancel()
		grpcSrv.GracefulStop()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		heartbeatSrv.Shutdown(ctx)
	}()

	go func() {
		log.Println("Heartbeat escuchando en http://localhost:8080")

		if err := heartbeatSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	log.Println("Servidor escuchando en http://localhost:50051")

	if err := grpcSrv.Serve(listener); err != nil {
		log.Fatal(err)
	}

}
