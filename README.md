# Monitor de Seguridad Distribuido

Sistema distribuido para el registro, detección y gestión de eventos de seguridad.

El proyecto utiliza múltiples réplicas de backend, comunicación síncrona mediante gRPC, descubrimiento dinámico de servicios con Consul y comunicación asíncrona mediante Apache Kafka.

```text
                              ┌─────────────────────┐
                              │      Frontend       │
                              │   localhost:8080    │
                              └──────────┬──────────┘
                                         │ gRPC
                                         ▼
                              ┌─────────────────────┐
                              │    Nginx Gateway    │
                              │   localhost:50051   │
                              └──────────┬──────────┘
                                         │
                               Service discovery
                                         │
                                      Consul
                                         │
                   ┌─────────────────────┼─────────────────────┐
                   ▼                     ▼                     ▼
             Events ×3             Detection ×3          Incidents ×3
                   │                     ▲                     ▲
                   │                     │                     │
                   └─ events.created ────┘                     │
                                         │                     │
                                         └─ alerts.created ────┘
                                                               │
                                                   incidents.created
                                                               │
                                                               ▼
                                                             Kafka

                   Events ───────────┐
                   Detection ────────┼──────────────> PostgreSQL
                   Incidents ────────┘
```

## Estructura

```text
computo-distribuido/
├── api/
│   ├── events.proto
│   ├── detection.proto
│   └── incident.proto
├── proto_gen/
├── kafka/
│   ├── kafka_events/
│   └── kafkax/
├── frontend/
├── gateway/
├── events-backend/
├── detection-backend/
├── incidents-backend/
├── docker-compose.yml
├── schema.sql
├── setup.bat
├── setup.sh
└── README.md
```

## Ejecución

### Windows

```cmd
setup.bat
```

### Linux

Para distribuciones basadas en Debian/Ubuntu:

```bash
chmod +x setup.sh
./setup.sh
```

### Manual

Para construir y levantar todos los servicios:

```bash
docker compose up --build
```

Después del primer build:

```bash
docker compose up
```

También puede ejecutarse en segundo plano:

```bash
docker compose up -d
```

Abrir el dashboard en:

```text
http://localhost:8080
```

## Arquitectura

### Frontend

El frontend está implementado en Go utilizando `html/template`.

Permite:

- Consultar eventos, alertas e incidentes.
- Filtrar eventos críticos.
- Filtrar alertas críticas.
- Filtrar incidentes abiertos.
- Crear eventos manualmente.
- Crear alertas manualmente.
- Crear incidentes manualmente.
- Cerrar incidentes abiertos.

El frontend no se comunica directamente con las réplicas de backend. Todas las operaciones pasan por el gateway mediante gRPC.

### Gateway

El gateway está implementado con Nginx y recibe las llamadas gRPC del frontend.

Mantiene un upstream independiente para:

```text
EventsService
DetectionService
IncidentsService
```

Las instancias disponibles son obtenidas dinámicamente mediante Consul.

`consul-template` actualiza la configuración de Nginx cuando las instancias registradas cambian, permitiendo distribuir las peticiones únicamente entre servicios disponibles.

El gateway expone:

```text
50051  gRPC
8080   heartbeat interno
```

### Consul

Consul se utiliza para service discovery.

Cada réplica de backend se registra al iniciar indicando:

- Identificador de instancia.
- Tipo de servicio.
- Dirección del contenedor.
- Puerto gRPC.
- Endpoint de heartbeat.

Los servicios registrados utilizan los nombres lógicos:

```text
events
detection
incidents
```

El gateway consulta a Consul y utiliza únicamente las instancias que pasan sus comprobaciones de salud.

Esto permite que las réplicas puedan incorporarse o retirarse sin mantener manualmente una lista estática de servidores en Nginx.

## gRPC

La comunicación síncrona entre el frontend, gateway y backends utiliza gRPC.

Los contratos están definidos en:

```text
api/events.proto
api/detection.proto
api/incident.proto
```

El código generado se comparte mediante:

```text
proto_gen/
```

Cada backend implementa su servicio correspondiente:

```text
EventsService
DetectionService
IncidentsService
```

gRPC se utiliza para operaciones donde el cliente necesita una respuesta inmediata, por ejemplo:

```text
CreateEvent
GetAllEvents
GetCriticalEvents

CreateAlert
GetAllAlerts
GetCriticalAlerts

CreateIncident
GetAllIncidents
GetOpenIncidents
CloseIncident
```

## Apache Kafka

Kafka se utiliza para la comunicación asíncrona entre los servicios.

Los eventos de dominio se encuentran definidos en:

```text
kafka/kafka_events/
```

La lógica compartida para productores, consumidores, creación de topics y reintentos se encuentra en:

```text
kafka/kafkax/
```

### Topics

El sistema utiliza tres topics principales:

```text
events.created
alerts.created
incidents.created
```

Cada topic utiliza tres particiones.

### Flujo

Cuando Events crea un evento, además de almacenarlo en PostgreSQL publica un mensaje `EventCreated`:

```text
Events
   │
   └── EventCreated
          │
          ▼
     events.created
          │
          ▼
      Detection
```

Detection consume `events.created`.

Cuando recibe un evento crítico, crea una alerta asociada y publica `AlertCreated`:

```text
Detection
    │
    └── AlertCreated
           │
           ▼
      alerts.created
           │
           ▼
       Incidents
```

Incidents consume `alerts.created`.

Cuando recibe una alerta crítica, crea un incidente y publica `IncidentCreated`:

```text
Incidents
    │
    └── IncidentCreated
             │
             ▼
      incidents.created
```

El flujo completo es:

```text
Evento crítico
      │
      ▼
 PostgreSQL
      │
      ▼
 EventCreated
      │
      ▼
 events.created
      │
      ▼
  Detection
      │
      ▼
    Alerta
      │
      ▼
 AlertCreated
      │
      ▼
 alerts.created
      │
      ▼
  Incidents
      │
      ▼
  Incidente
      │
      ▼
IncidentCreated
      │
      ▼
incidents.created
```

### Consumer groups

Las réplicas de un mismo servicio pertenecen al mismo consumer group.

```text
Detection:
detection-service

Incidents:
incidents-service
```

Esto permite que las tres réplicas compartan el trabajo.

Un mensaje de una partición es procesado por una única instancia dentro del grupo, mientras que Kafka puede distribuir otras particiones entre las demás réplicas.

## Reintentos y commits

Los consumidores obtienen mensajes mediante `FetchMessage`.

Cada mensaje puede intentar procesarse hasta tres veces.

El offset se confirma mediante `CommitMessages` únicamente cuando el procesamiento termina correctamente.

```text
mensaje
   │
   ▼
handler
   │
   ├── éxito ─────> commit
   │
   └── error
        │
        ├── retry 1
        ├── retry 2
        └── retry 3
```

Esto evita marcar como consumido un mensaje cuyo procesamiento haya fallado.

## Events Backend

Existen tres réplicas idénticas:

```text
events-backend-1
events-backend-2
events-backend-3
```

Responsabilidades:

- Registrar eventos de seguridad.
- Consultar todos los eventos.
- Consultar eventos críticos.
- Persistir eventos en PostgreSQL.
- Publicar `EventCreated` en Kafka.

Un evento contiene:

```text
id
origen
tipo
severidad
fecha
atendido
```

Al crearse, un evento comienza con:

```text
atendido = false
```

## Detection Backend

Existen tres réplicas idénticas:

```text
detection-backend-1
detection-backend-2
detection-backend-3
```

Responsabilidades:

- Registrar y consultar alertas.
- Consultar alertas críticas.
- Consumir `events.created`.
- Detectar eventos críticos.
- Crear alertas relacionadas con eventos.
- Publicar `AlertCreated` en Kafka.

Las alertas mantienen una referencia al evento que las originó:

```text
alertas.evento_id → eventos.id
```

## Incidents Backend

Existen tres réplicas idénticas:

```text
incidents-backend-1
incidents-backend-2
incidents-backend-3
```

Responsabilidades:

- Registrar incidentes.
- Consultar todos los incidentes.
- Consultar incidentes abiertos.
- Consumir `alerts.created`.
- Crear incidentes a partir de alertas críticas.
- Publicar `IncidentCreated`.
- Cerrar incidentes.

Los incidentes nuevos comienzan con:

```text
estado = Abierto
```

Al cerrar un incidente:

```text
estado = Cerrado
fecha_cierre = CURRENT_TIMESTAMP
```

## Ciclo de vida

El sistema implementa un ciclo completo desde la detección hasta la resolución:

```text
Evento crítico
      │
      ▼
    Alerta
      │
      ▼
Incidente abierto
      │
      ▼
Operador cierra incidente
      │
      ▼
Incidente cerrado
      │
      ▼
¿Quedan incidentes abiertos
para el mismo evento?
      │
   ┌──┴──┐
   │     │
  Sí     No
   │     │
   │     ▼
   │  evento.atendido = true
   │
   ▼
evento.atendido = false
```

De esta forma, un evento únicamente se considera atendido cuando ya no existen incidentes abiertos relacionados con él.

## PostgreSQL

PostgreSQL es compartido por las distintas réplicas.

Las tablas principales son:

```text
eventos
   │
   ▼
alertas
   │
   ▼
incidentes
```

Las relaciones son:

```text
alertas.evento_id
    → eventos.id

incidentes.alerta_id
    → alertas.id
```

Los datos persisten mediante el volumen:

```text
postgres_data
```

Por esta razón, ejecutar:

```bash
docker compose down
```

no elimina la información almacenada.

Eliminar los volúmenes mediante `-v` también eliminaría la base de datos persistente.

## Healthchecks y arranque

PostgreSQL y Kafka utilizan comprobaciones de salud.

Los backends esperan a que sus dependencias estén disponibles antes de iniciar.

En particular, Kafka puede tardar varios segundos en inicializar completamente el broker aun cuando su contenedor ya se encuentre iniciado.

Por esta razón los backends dependen de:

```text
Kafka → service_healthy
```

en lugar de limitarse a comprobar que el contenedor se encuentre iniciado.

Esto evita que los backends intenten crear topics o conectarse al broker antes de que Kafka esté preparado para recibir conexiones.

## Load balancing

Cada tipo de backend posee tres instancias:

```text
events-backend-1
events-backend-2
events-backend-3

detection-backend-1
detection-backend-2
detection-backend-3

incidents-backend-1
incidents-backend-2
incidents-backend-3
```

Consul mantiene información sobre qué instancias están disponibles.

Nginx utiliza esa información para distribuir las llamadas gRPC entre las réplicas saludables.

Kafka realiza adicionalmente su propia distribución de trabajo entre las réplicas que pertenecen al mismo consumer group.

Por lo tanto, el sistema utiliza dos mecanismos distintos de distribución:

```text
gRPC
Frontend → Gateway → réplica saludable

Kafka
Topic → Consumer Group → réplica consumidora
```

## Tecnologías

```text
Go
gRPC
Protocol Buffers
Apache Kafka
PostgreSQL
Nginx
Consul
consul-template
Docker
Docker Compose
html/template
```

## Prueba del flujo completo

El flujo puede probarse directamente desde el dashboard:

1. Crear un evento con severidad `Crítica`.
2. Esperar a que Kafka propague el evento.
3. Actualizar el dashboard.
4. Verificar que se creó una alerta crítica.
5. Verificar que se creó un incidente abierto.
6. Cerrar el incidente desde el dashboard.
7. Actualizar nuevamente.
8. Verificar que el incidente aparece como `Cerrado`.
9. Verificar que el evento aparece como atendido.

Debido a que Kafka realiza procesamiento asíncrono, la alerta y el incidente pueden tardar brevemente en aparecer después de crear el evento.