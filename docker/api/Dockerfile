FROM golang:1.27-alpine AS build

WORKDIR /src

COPY go.mod ./
COPY . .
RUN mkdir -p /out && CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/api ./cmd/api

FROM alpine:3.22

COPY --from=build /out/api /api
COPY --from=build /src/policies/delegation.cedar /policies/delegation.cedar

EXPOSE 8080
ENV PORT=8080
ENV CEDAR_POLICY_PATH=/policies/delegation.cedar

USER 65534:65534
ENTRYPOINT ["/api"]