FROM golang:1.26-alpine AS build

WORKDIR /app

COPY proto_gen ./proto_gen
COPY frontend ./frontend

WORKDIR /app/frontend

RUN go mod download
RUN go build -o frontend-server .

FROM alpine:latest

WORKDIR /app

COPY --from=build /app/frontend/frontend-server .
COPY --from=build /app/frontend/index.html .

EXPOSE 8080

CMD ["./frontend-server"]