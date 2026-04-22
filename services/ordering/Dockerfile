FROM golang:1.22-alpine AS builder
WORKDIR /app
COPY go.mod ./
COPY src ./src
# go mod tidy downloads deps and regenerates go.sum in one step
RUN go mod tidy
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /ordering ./src/main.go

FROM alpine:3.20
WORKDIR /app
COPY --from=builder /ordering /ordering
EXPOSE 5000
CMD ["/ordering"]
