# Monitor de Seguridad Distribuido

Sistema distribuido para el registro, detección y gestión de eventos de seguridad.

El proyecto utiliza múltiples réplicas de backend, comunicación síncrona mediante gRPC, descubrimiento dinámico de servicios con Consul y comunicación asíncrona mediante Apache Kafka.

```text
                              ┌─────────────────────┐
                              │      Frontend       │
                              │    Interfaz web     │
                              └──────────┬──────────┘
                                         │ gRPC
                                         ▼
                              ┌─────────────────────┐
                              │    Nginx Gateway    │
                              │   gateway:50051     │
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

## Despliegue

En Windows, abre `setup.bat` y elige uno de los siguientes modos.

| Modo | Requisitos | Qué hace |
| --- | --- | --- |
| Minikube con TAR | Minikube, VirtualBox y los dos TAR de la entrega | Importa las imágenes verificadas y despliega Kubernetes. |
| Minikube desde código | Minikube y VirtualBox | Construye las cinco imágenes dentro de Minikube y aplica los mismos manifiestos. |
| Docker Compose desde código | Docker y Compose activos | Construye la aplicación y abre el frontend en `http://localhost:8080/`. |

Para Minikube, mantén Docker Desktop apagado. Para Compose, detén Minikube
con `minikube stop -p security-monitor`. La primera ejecución necesita
Internet para obtener imágenes públicas y, si compilas, dependencias Go.

El modo con TAR busca un archivo `security-monitor-mtls*.tar` y un archivo
`security-monitor-otel*.tar` en `infra/cluster/images`. También puedes
seleccionar el modo o proporcionar rutas explícitas:

```powershell
.\setup.bat -Mode Archives
.\setup.bat -Mode Source
.\setup.bat -Mode Compose
.\setup.bat -MtlsArchive 'C:\Entrega\mtls.tar' -OtelArchive 'C:\Entrega\otel.tar'
```

En Linux con Docker y Compose instalados, ejecuta
`docker compose up --build --detach --wait` desde la raíz. Minikube usa
`infra/cluster/kubernetes` como único perfil. Los dos entornos inicializan
PostgreSQL con `infra/cluster/kubernetes/schema.sql` y guardan sus datos en
volúmenes independientes.

En la prueba de Compose, el evento normal 28 no generó alertas. El crítico
29 generó la alerta 20 y el incidente 21. Al cerrar el incidente, PostgreSQL
devolvió `Cerrado` y `atendido=true`. El arranque de los backends espera
que Kafka responda a una consulta del coordinador de grupos de consumidores.

## Kubernetes, mTLS y observabilidad

El instalador aplica `infra/cluster/kubernetes`, aprovisiona los Secrets
que falten y espera a las dependencias antes de comprobar los backends.
Hay tres ReplicaSets activos por microservicio, con un Pod por ReplicaSet.
Los tres Pods de cada servicio se registran en Consul.

mTLS cubre frontend a gateway y gateway a backends. El gateway verifica los
nombres lógicos de los servicios aunque Consul devuelva IPs. Los scripts
generan las autoridades y credenciales en la VM, fuera de Git. HTTP, Kafka,
PostgreSQL y Consul conservan los protocolos de la aplicación. Compose es
la ruta local de desarrollo y utiliza la configuración gRPC sin mTLS.

OpenTelemetry propaga `trace_id` por gRPC y Kafka. Busca ese identificador en
los logs JSON con `kubectl logs -l backend=events` y los selectores equivalentes
para Detection e Incidents. Prometheus almacena las operaciones y sus
latencias. Jaeger conserva las trazas en memoria. Grafana ofrece un
dashboard de operaciones por segundo y latencia p95. Se usa Jaeger 2.20.0
por compatibilidad con las consultas de Grafana 12.2.

```powershell
kubectl --context security-monitor -n security-monitor get deployment,rs,pod,pvc
kubectl --context security-monitor -n security-monitor port-forward svc/grafana 3000:3000
```

Abre `http://localhost:3000` y usa el usuario `admin` con la contraseña del
Secret `grafana-admin`. El operador puede consultarla en una terminal privada.
El frontend se abre automáticamente desde `setup.bat`. En Minikube también
puedes obtener su dirección con `minikube -p security-monitor ip` y el puerto
`30080`. El puerto `8080` de localhost corresponde a Compose.

### Demostrar la trazabilidad en Minikube

1. Crea un evento crítico desde el frontend y espera su alerta e incidente.
2. En Grafana abre **Explore**, elige **Jaeger** y busca el servicio
   `frontend` y la operación `/EventsService/CreateEvent`. Abre la traza
   reciente y copia su `trace_id`.
3. Busca el mismo ID en los logs. Cambia el selector para ver cada backend:

   ```powershell
   kubectl --context security-monitor -n security-monitor logs -l backend=detection --since=10m --tail=-1 --prefix | Select-String -SimpleMatch 'PEGA_EL_TRACE_ID'
   ```

4. En el dashboard **Monitor de Seguridad Distribuido**, abre un ejemplar
   del panel de latencia para navegar desde la métrica hasta su traza.

Para consultar Jaeger directamente, mantén abierta otra terminal con
`kubectl --context security-monitor -n security-monitor port-forward svc/jaeger 16686:16686`
y abre `http://localhost:16686`. Si Jaeger se reinicia, crea una traza
nueva. El cierre usa otra operación, `/IncidentsService/CloseIncident`,
actualiza PostgreSQL y no publica un mensaje en Kafka.

La prueba anterior en Minikube confirmó que el evento normal 13 no generó
alertas y que el crítico 14 creó la alerta 7 y el incidente 9. Al cerrarlo,
PostgreSQL devolvió `Cerrado` y `atendido=true`. La traza
`6e905a4605d0378c5de7fcaaff858b25` apareció en los logs, siete spans de
Jaeger y siete ejemplares del histograma de Prometheus. Ambas fuentes de
Grafana devolvieron OK.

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