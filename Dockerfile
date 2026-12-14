FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY backend/*.go ./backend/
COPY backend/templates/login.html ./backend/templates/login.html
COPY backend/static/default-icon.svg ./backend/static/default-icon.svg
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /simplemark ./backend

FROM alpine:3.20
RUN apk add --no-cache ca-certificates docker-cli docker-cli-compose docker-cli-buildx
WORKDIR /app
COPY --from=build /simplemark /app/simplemark
COPY backend/templates /app/templates
COPY backend/static /app/static
COPY backend/templates/index.html /app/index.html

ENV DATA_DIR=/data HOST_URL= PORT=8090
VOLUME ["/data"]
EXPOSE 8090
CMD ["/app/simplemark"]
