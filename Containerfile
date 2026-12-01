# Build: podman build -t beacon-hub -f Containerfile .
FROM docker.io/library/golang:1.26 AS build
WORKDIR /src
COPY hub/go.mod hub/go.sum ./
RUN go mod download
COPY hub/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /beacon-hub . && mkdir -m 0775 /data

FROM registry.access.redhat.com/ubi9/ubi-micro:latest
COPY --from=build /beacon-hub /usr/local/bin/beacon-hub
COPY --from=build --chown=1001:0 /data /data
# OpenShift runs containers as a random UID in group 0; /data must be group-writable.
USER 1001
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/beacon-hub", "-listen", ":8080", "-db", "/data/beacon.db"]
