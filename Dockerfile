FROM golang:1.26.2-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /telemetry .

FROM scratch
COPY --from=build /telemetry /telemetry
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/telemetry"]
