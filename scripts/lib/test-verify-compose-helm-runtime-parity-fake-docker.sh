#!/usr/bin/env bash
set -euo pipefail
args="$*"
if [[ "${args}" == *"docker-compose.remote-e2e.observability.yaml"* && "${args}" == *"config --services"* ]]; then
    cat <<'EOF'
collector-loki
collector-tempo
EOF
    exit 0
fi
if [[ "${args}" == *"docker-compose.remote-e2e.yaml"* && "${args}" == *"config --services"* ]]; then
    cat <<'EOF'
git-satellite-seed
eshu
mcp-server
ingester
projector
resolution-engine
claim-plane
workflow-coordinator
webhook-satellite
webhook-intake
EOF
    if [ "${ESHU_FAKE_PARITY_MISSING_REMOTE:-0}" = "1" ]; then
        exit 0
    fi
    printf 'collector-vulnerability-intelligence\n'
    exit 0
fi
if [[ "${args}" == *"docker-compose.remote-e2e.yaml config"* ]]; then
    printf '%s\n' 'services:
  eshu:
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://localhost:8080/healthz"]
    environment:
      ESHU_GRAPH_BACKEND: nornicdb
      ESHU_POSTGRES_DSN: postgresql://eshu:change-me@postgres:5432/eshu
      NEO4J_URI: bolt://nornicdb:7687
      ESHU_PROMETHEUS_METRICS_PORT: "9464"
  mcp-server:
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://localhost:8080/healthz"]
    environment:
      ESHU_GRAPH_BACKEND: nornicdb
      ESHU_POSTGRES_DSN: postgresql://eshu:change-me@postgres:5432/eshu
      NEO4J_URI: bolt://nornicdb:7687
      ESHU_PROMETHEUS_METRICS_PORT: "9464"'
    exit 0
fi
if [[ "${args}" == *"docker-compose.yaml config --services"* ]]; then
    cat <<'EOF'
neo4j
postgres
db-migrate
workspace-setup
git-satellite-seed
bootstrap-index
eshu
mcp-server
ingester
resolution-engine
EOF
    exit 0
fi
if [[ "${args}" == *"docker-compose.yaml config"* ]]; then
    printf '%s\n' 'services:
  eshu:
    environment:
      ESHU_GRAPH_BACKEND: neo4j
      ESHU_POSTGRES_DSN: postgresql://eshu:change-me@postgres:5432/eshu
      NEO4J_URI: bolt://neo4j:7687
      ESHU_PROMETHEUS_METRICS_PORT: "9464"
  mcp-server:
    environment:
      ESHU_GRAPH_BACKEND: neo4j
      ESHU_POSTGRES_DSN: postgresql://eshu:change-me@postgres:5432/eshu
      NEO4J_URI: bolt://neo4j:7687
      ESHU_PROMETHEUS_METRICS_PORT: "9464"
  core-api:
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://localhost:8080/health"]
  ingester:
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://localhost:8080/healthz"]'
    exit 0
fi
printf 'unexpected docker args: %s\n' "${args}" >&2
exit 1
