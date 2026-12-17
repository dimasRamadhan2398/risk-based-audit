# =============================================================================
# Tenant stack — __CLIENT_NAME__ (__SLUG__)
#
# GENERATED FILE. Do not edit by hand.
# Rendered from scripts/templates/docker-compose.tenant.yml.tpl by
# scripts/generate-tenant-stack.sh. Re-run the generator to regenerate.
#
# Shared with the control-plane stack (backend/docker-compose.yml), reached by
# network alias over the external rb_audit_network bridge:
#     postgres, redis, kafka, python-ai
#
# Per tenant (isolated): the five Go services, Kong, and the Nuxt frontend.
# Every service name carries the __SLUG__ suffix so its network alias is unique
# on the shared bridge — without that, two tenants both publishing the alias
# "auth-service" would make cross-tenant routing a DNS coin flip.
#
# Build contexts are relative to this file's location: backend/tenants/__SLUG__/
#
# Images are named per tenant and tagged per build
# (rb_audit_tenant___SLUG___<service>:${TENANT_IMAGE_TAG}, tag from .env).
# Building this tenant therefore never replaces an image another tenant or the
# control plane runs, and the previous tag stays available for a rollback.
# =============================================================================

name: rb_audit_tenant___SLUG__

x-tenant-env: &tenant-env
  # Isolated database per service. The config key is `database.name`, which
  # viper's env-key replacer maps to DATABASE_NAME. DB_NAME is bound to nothing
  # and is silently ignored — it would fall back to the shared database.
  DATABASE_HOST: postgres
  DATABASE_PORT: "5432"
  DATABASE_USERNAME: postgres
  DATABASE_PASSWORD: postgres
  DATABASE_SSLMODE: disable

  # Redis is shared, so each tenant gets its own logical DB index. Sessions,
  # MFA challenges and rate-limit counters are plain keys with no tenant
  # prefix — on a shared index they would collide across tenants.
  # NOTE: Redis allows 16 logical DBs by default (0-15); index 0 belongs to the
  # control plane, so this scheme supports 15 tenants before `databases` has to
  # be raised in the Redis config.
  REDIS_HOST: redis
  REDIS_PORT: "6379"
  REDIS_DB: "__REDIS_DB__"

  # Per-tenant signing material. The stock config.yaml ships one hardcoded
  # jwt.secret shared by every service in the repo — leaving it in place would
  # mean a token minted for one tenant validates on every other tenant.
  JWT_SECRET: __JWT_SECRET__
  APP_SIGNATURE_KEY: __SIGNATURE_KEY__

  APP_APP_ENV: production

services:

  # ===========================================================================
  # AUTH SERVICE
  # ===========================================================================
  auth-service-__SLUG__:
    build:
      context: ../../auth-service
      dockerfile: Dockerfile
    image: rb_audit_tenant___SLUG___auth_service:__IMAGE_TAG__
    container_name: rb_audit___SLUG___auth_service
    environment:
      <<: *tenant-env
      DATABASE_NAME: rb_audit_auth___SLUG__
      KAFKA_SERVICE_NAME: auth-service-__SLUG__
      # Tenant services must not be able to mint Resend sending domains — that
      # is a control-plane privilege. The /api/v1/resend route is absent from
      # this tenant's Kong config; leaving the key empty is the second lock.
      RESEND_MASTER_API_KEY: ""
      # Outbound email through the shared Resend sending domain, authenticated
      # with this tenant's own sending-only key. Written to .env by
      # scripts/provision-tenant-email.sh. Left unset, viper ignores the empty
      # values and falls back to config.yaml (Mailtrap sandbox, no delivery).
      SMTP_HOST: ${TENANT_SMTP_HOST:-}
      SMTP_PORT: ${TENANT_SMTP_PORT:-}
      SMTP_USERNAME: ${TENANT_SMTP_USERNAME:-}
      SMTP_PASSWORD: ${TENANT_SMTP_PASSWORD:-}
      SMTP_FROM: ${TENANT_SMTP_FROM:-}
    # No `seed` here: onboard-tenant.sh already ran migrate + seed against this
    # tenant's database. Re-seeding on every container restart would resurrect
    # deleted rows and reset the admin password.
    command: ["./auth", "serve"]
    networks:
      - rb_audit_network
    restart: unless-stopped

  # ===========================================================================
  # AUDIT SERVICE
  # ===========================================================================
  audit-service-__SLUG__:
    build:
      context: ../../audit-service
      dockerfile: Dockerfile
    image: rb_audit_tenant___SLUG___audit_service:__IMAGE_TAG__
    container_name: rb_audit___SLUG___audit_service
    environment:
      <<: *tenant-env
      DATABASE_NAME: rb_audit_audit___SLUG__
      KAFKA_SERVICE_NAME: audit-service-__SLUG__
      # This tenant's own master/auth services. The bare aliases
      # "master-service" / "auth-service" on the shared bridge are the control
      # plane's. audit-service also derives these from KAFKA_SERVICE_NAME; the
      # explicit values make the target visible and survive a rename.
      MASTER_SERVICE_URL: http://master-service-__SLUG__:8002
      AUTH_SERVICE_URL: http://auth-service-__SLUG__:8001
      # Kafka is shared. The prefix moves this tenant's Audit Universe events
      # to __SLUG__.audit-universe.events (same key as risk-service below, so
      # producer and consumer agree), and the group id keeps this consumer out
      # of the control plane's group — sharing it would split partitions
      # between stacks and each would silently miss the other's events.
      # department.events is still shared until master-service honours the
      # prefix; the per-tenant group at least stops it being split.
      KAFKA_TOPIC_PREFIX: __SLUG__
      KAFKA_CONSUMER_GROUP_ID: audit-service-annual-plan-sync-__SLUG__
      # Evidence stays in this tenant's VPS silo. Google Drive is blocked by
      # architecture policy — the shared service-account credentials would put
      # every tenant's fieldwork in one Drive account.
      GDRIVE_ENABLED: "false"
      # Malware scanning for every upload. Tenants share the clamav service of
      # the control-plane stack (backend/docker-compose.prod.yml), reached over
      # rb_audit_network. The scanner keeps no tenant data, so sharing it does
      # not cross tenants. If that stack is down, uploads here fail closed (503).
      CLAMAV_ADDRESS: clamav:3310
      CLAMAV_MODE: required
      # Internal control assessment thresholds (days), from this tenant's .env
      # (written by generate-tenant-stack.sh). Read at migrate time and inserted
      # into the settings table only if missing; ADMIN edits them afterwards.
      IC_LHA_DUE_DAYS: "${TENANT_IC_LHA_DUE_DAYS:-30}"
      IC_MGMT_RESPONSE_DUE_DAYS: "${TENANT_IC_MGMT_RESPONSE_DUE_DAYS:-14}"
    volumes:
      # Dedicated evidence silo, always <TENANT_STORAGE_ROOT>/<slug> (rendered
      # by generate-tenant-stack.sh). audit-service writes to ./uploads relative
      # to its WORKDIR (/root), and serves it back at GET /uploads.
      - __STORAGE_DIR__:/root/uploads
    command: ["./audit", "serve"]
    networks:
      - rb_audit_network
    restart: unless-stopped

  # ===========================================================================
  # MASTER SERVICE
  # ===========================================================================
  master-service-__SLUG__:
    build:
      context: ../../master-service
      dockerfile: Dockerfile
    image: rb_audit_tenant___SLUG___master_service:__IMAGE_TAG__
    container_name: rb_audit___SLUG___master_service
    environment:
      <<: *tenant-env
      DATABASE_NAME: rb_audit_master___SLUG__
      KAFKA_SERVICE_NAME: master-service-__SLUG__
      # QA and consulting imports are scanned by the shared clamav service (see
      # the audit-service note above). Fails closed when it is unreachable.
      CLAMAV_ADDRESS: clamav:3310
      CLAMAV_MODE: required
    command: ["./master", "serve"]
    networks:
      - rb_audit_network
    restart: unless-stopped

  # ===========================================================================
  # RISK SERVICE
  # ===========================================================================
  risk-service-__SLUG__:
    build:
      context: ../../risk-service
      dockerfile: Dockerfile
    image: rb_audit_tenant___SLUG___risk_service:__IMAGE_TAG__
    container_name: rb_audit___SLUG___risk_service
    environment:
      <<: *tenant-env
      DATABASE_NAME: rb_audit_risk___SLUG__
      KAFKA_SERVICE_NAME: risk-service-__SLUG__
      # This tenant's own master-service (also derived from KAFKA_SERVICE_NAME)
      MASTER_SERVICE_URL: http://master-service-__SLUG__:8002
      # Publishes to __SLUG__.audit-universe.events (created by the relay on
      # first connect; onboard-tenant.sh also pre-creates it). Must match
      # audit-service-__SLUG__ above.
      KAFKA_TOPIC_PREFIX: __SLUG__
      # risk-service is the only service that seeds at boot. Left enabled it
      # injects ~570 rows of sample risk data into any empty tenant database
      # the moment the container starts, so a client's "clean slate" instance
      # would ship pre-loaded with someone else's example risks.
      SEED_ON_BOOT: "false"
      # Excel imports are scanned by the shared clamav service. Fails closed when unreachable.
      CLAMAV_ADDRESS: clamav:3310
      CLAMAV_MODE: required
    command: ["./risk", "serve"]
    networks:
      - rb_audit_network
    restart: unless-stopped

  # ===========================================================================
  # ANALYTICS SERVICE
  #
  # Stateless: cmd/main.go starts a gin server and holds no database handle —
  # it forwards scoring requests to the shared python-ai model server. Run per
  # tenant anyway so this tenant's Kong has an upstream it owns.
  # ===========================================================================
  analytics-service-__SLUG__:
    build:
      context: ../../analytics-service
      dockerfile: Dockerfile
    image: rb_audit_tenant___SLUG___analytics_service:__IMAGE_TAG__
    container_name: rb_audit___SLUG___analytics_service
    environment:
      # analytics-service enforces the stack JWT too, so it needs the same
      # per-tenant secret as its siblings - without the anchor it refuses to
      # start (and previously served every aggregate unauthenticated).
      <<: *tenant-env
      PYTHON_AI_URL: http://python-ai:8000
      PYTHON_AI_API_KEY: ${PYTHON_AI_API_KEY:-auditsphere_ai_key_2026_k33f01}
      INTERNAL_RETRAIN_TOKEN: ${INTERNAL_RETRAIN_TOKEN:-dev-internal-token}
    networks:
      - rb_audit_network
    restart: unless-stopped

  # ===========================================================================
  # KONG GATEWAY
  # ===========================================================================
  kong-__SLUG__:
    image: kong:3.4
    container_name: rb_audit___SLUG___kong
    depends_on:
      - auth-service-__SLUG__
      - audit-service-__SLUG__
      - master-service-__SLUG__
      - risk-service-__SLUG__
      - analytics-service-__SLUG__
    volumes:
      - ./kong:/usr/local/kong/declarative:ro
    environment:
      KONG_DATABASE: "off"
      KONG_DECLARATIVE_CONFIG: /usr/local/kong/declarative/kong.yml
      KONG_PROXY_LISTEN: 0.0.0.0:8080, 0.0.0.0:8443 ssl http2
      KONG_ADMIN_LISTEN: 0.0.0.0:8001
      KONG_LOG_LEVEL: info
      KONG_PLUGINS: bundled
      KONG_NGINX_WORKER_PROCESSES: 1
      KONG_NGINX_PROXY_PROXY_BUFFERING: "off"
      KONG_CLIENT_MAX_BODY_SIZE: 100m
      KONG_NGINX_PROXY_CLIENT_MAX_BODY_SIZE: 100m
    ports:
      # Bound to loopback: host Nginx terminates TLS for __API_DOMAIN__ and
      # proxies here. Publishing 0.0.0.0 would expose the tenant API gateway
      # on the VPS public IP, bypassing Nginx and the certificate.
      - "127.0.0.1:__KONG_PORT__:8080"
      - "127.0.0.1:__KONG_ADMIN_PORT__:8001"
    healthcheck:
      test: ["CMD", "kong", "health"]
      interval: 10s
      timeout: 5s
      retries: 5
      start_period: 30s
    networks:
      - rb_audit_network
    restart: unless-stopped

  # ===========================================================================
  # FRONTEND (Nuxt 4)
  # ===========================================================================
  frontend-__SLUG__:
    build:
      context: ../../../frontend
      dockerfile: Dockerfile
    image: rb_audit_tenant___SLUG___frontend:__IMAGE_TAG__
    container_name: rb_audit___SLUG___frontend
    depends_on:
      - kong-__SLUG__
    ports:
      - "127.0.0.1:__FE_PORT__:3000"
    environment:
      NODE_ENV: production
      HOST: 0.0.0.0
      PORT: "3000"

      # Browser-facing: same-origin /api/v1, proxied by the Nuxt server below.
      # Keeping the browser on one origin means no preflight and no third-party
      # cookie handling for the tenant domain.
      API_BASE_URL: /api/v1
      ANALYTICS_API_BASE_URL: /api/analytics
      PYTHON_AI_BASE_URL: /api/python-ai
      NUXT_PUBLIC_AUTH_SERVICE_BASE_URL: /api/v1
      NUXT_PUBLIC_AUDIT_SERVICE_BASE_URL: /api/v1
      NUXT_PUBLIC_RISK_SERVICE_BASE_URL: /api/v1
      NUXT_PUBLIC_MASTER_SERVICE_BASE_URL: /api/v1

      # Server-side proxy targets: this tenant's gateway, by container alias.
      # Read at runtime by frontend/server/middleware/api-proxy.ts. All four
      # must point at kong-__SLUG__: an unset one can fall back to the value baked
      # into the shared .output at build time, which is the production gateway
      # ("kong" on rb_audit_network). /uploads and /api/python-ai are routed by
      # this tenant's kong.yml (audit-service and python-ai-service).
      API_BASE_URL_SERVER: http://kong-__SLUG__:8080/api/v1/**
      ANALYTICS_API_BASE_URL_SERVER: http://kong-__SLUG__:8080/api/analytics/**
      PYTHON_AI_BASE_URL_SERVER: http://kong-__SLUG__:8080/api/python-ai/**
      UPLOADS_BASE_URL_SERVER: http://kong-__SLUG__:8080/uploads/**
    networks:
      - rb_audit_network
    restart: unless-stopped

networks:
  rb_audit_network:
    name: rb_audit_network
    external: true
