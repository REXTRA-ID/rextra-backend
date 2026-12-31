FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/rextra main.go

# Tanpa shell, bukan root; sudah berisi sertifikat CA dan zona waktu.
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/rextra ./rextra
# Dibaca saat berjalan: templat email dan data awal.
COPY --from=build /src/internal/pkg/email/template ./internal/pkg/email/template
COPY --from=build /src/db/seeder/data ./db/seeder/data
ENV GIN_MODE=release
# Coolify memindahkan pengunjung ke versi baru hanya setelah ini berhasil, dan
# membaca angkanya dari baris ini. Selama start-period kegagalan tidak dihitung.
HEALTHCHECK --interval=5s --timeout=5s --start-period=20s --retries=12 CMD ["/app/rextra", "--health"]
ENTRYPOINT ["/app/rextra"]
