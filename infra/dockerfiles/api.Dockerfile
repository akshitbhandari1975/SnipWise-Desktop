# Control-plane API image.
#
# The agent is NOT built here. A container cannot reach the OS clipboard or
# own a tray icon; the agent ships as a native installer. See PROJECT.md §3.

# ---- build ----------------------------------------------------------------
FROM golang:1.26-alpine AS build

WORKDIR /src

# Copy manifests first so dependency download is cached independently of source
# changes, which is the difference between a 5-second and a 90-second rebuild.
#
# Only go.mod is copied, never go.sum. A module with no external requires has
# no go.sum at all (`go mod tidy` does not create an empty one), and a Docker
# COPY of a wildcard that matches nothing is a hard error. `go mod download`
# below repopulates go.sum from the committed manifests, so the layer is still
# invalidated whenever a dependency changes.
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
COPY services/api/ ./services/api/

ARG VERSION=dev

# CGO off so the binary is static and runs on a distroless base. The api has no
# cgo dependency, so this costs nothing.
RUN CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/api \
      ./services/api/cmd/api

# ---- runtime --------------------------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot

# Nonroot is not optional: a containerised control plane should not be root in
# its own namespace, least of all one that will hold auth tokens.
COPY --from=build /out/api /api

USER nonroot:nonroot
EXPOSE 8080

ENTRYPOINT ["/api"]
