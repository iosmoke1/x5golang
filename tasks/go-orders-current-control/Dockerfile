FROM golang:1.25-bookworm AS development
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .

FROM development AS build
RUN CGO_ENABLED=0 go build -o /out/api ./cmd/api && CGO_ENABLED=0 go build -o /out/migrate ./cmd/migrate && CGO_ENABLED=0 go build -o /out/status ./cmd/status

FROM alpine:3.22 AS runtime
WORKDIR /app
COPY --from=build /out/api /out/migrate /out/status ./
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app/api"]
