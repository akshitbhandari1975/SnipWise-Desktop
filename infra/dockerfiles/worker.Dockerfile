# Background worker image. Same build discipline as the api; see
# infra/dockerfiles/api.Dockerfile for the reasoning behind each layer.

FROM golang:1.26-alpine AS build

WORKDIR /src

COPY go.work ./
COPY pkg/go.mod ./pkg/
COPY gen/go/go.mod ./gen/go/
COPY services/api/go.mod ./services/api/
COPY services/worker/go.mod ./services/worker/
COPY services/sync-gw/go.mod ./services/sync-gw/
COPY agent/go.mod ./agent/

RUN go mod download

COPY pkg/ ./pkg/
COPY gen/go/ ./gen/go/
COPY services/worker/ ./services/worker/

ARG VERSION=dev

RUN CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/worker \
      ./services/worker/cmd/worker

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/worker /worker

USER nonroot:nonroot

ENTRYPOINT ["/worker"]
