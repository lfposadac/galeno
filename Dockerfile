# Galeno: binario estático sin shell ni root.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /galeno ./cmd/galeno

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /galeno /galeno
EXPOSE 8080
USER nonroot
ENTRYPOINT ["/galeno"]
