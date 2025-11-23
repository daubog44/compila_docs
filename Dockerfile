# Stage 1: Build the Go application
FROM golang:1.24 AS builder

WORKDIR /app

# Copy go mod and sum files
COPY go.mod go.sum ./

# Download all dependencies
RUN go mod download

# Copy the source code
COPY . .

# Build the application
# CGO_ENABLED=0 creates a statically linked binary, which is essential for scratch/alpine
RUN CGO_ENABLED=0 GOOS=linux go build -o go-doc-analyzer .

# Stage 2: Run the application
FROM alpine:latest

WORKDIR /app

# Install ca-certificates for HTTPS requests
RUN apk --no-cache add ca-certificates

# Copy the binary from the builder stage
COPY --from=builder /app/go-doc-analyzer .

# Copy templates
COPY --from=builder /app/templates ./templates

# Copy .env file (Note: In production, it's better to pass environment variables directly via Docker/K8s)
# For this setup, we assume the user might want to copy it if it exists, or mount it. 
# We'll copy it if it exists in the context, but ignore error if not found (Docker COPY fails if file missing)
# To handle optional .env safely in Dockerfile, we usually don't COPY it and expect a volume mount or ENV vars.
# However, to match user's local dev experience:
# COPY .env .env 
# (Commenting out to encourage env var usage or volume mount)

# Expose the application port
EXPOSE 8080

# Run the binary
CMD ["./go-doc-analyzer"]
