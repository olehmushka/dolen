# Dolen backend. Build context: backend/.
# Keep in step with the go directive in go.mod.
FROM golang:1.26.12-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/dolenctl ./cmd/dolenctl

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /server
# Admin commands: docker compose exec backend dolenctl <command>
COPY --from=build /out/dolenctl /usr/local/bin/dolenctl
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/server"]
