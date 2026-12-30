FROM golang:1.27@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The programs that machines download, signed with a key made for this image only.
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -o /api ./cmd/api && sh tools/build-agents.sh

FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 mesh && \
    mkdir -p /app/data /home/mesh/.computemesh && chown -R 10001:10001 /app/data /home/mesh/.computemesh
WORKDIR /app
COPY --from=build /api /usr/local/bin/api
COPY --from=build /src/bin/dist /app/bin/dist
COPY deploy/local/start.sh /usr/local/bin/start
USER 10001:10001
ENV HOME=/home/mesh
CMD ["sh", "/usr/local/bin/start"]
