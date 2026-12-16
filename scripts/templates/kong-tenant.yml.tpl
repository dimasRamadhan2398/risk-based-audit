_format_version: "3.0"
_transform: true

# =============================================================================
# Kong declarative config — tenant: __CLIENT_NAME__ (__SLUG__)
#
# GENERATED FILE. Do not edit by hand.
# Rendered from scripts/templates/kong-tenant.yml.tpl by
# scripts/generate-tenant-stack.sh. Re-run the generator to regenerate.
#
# Every upstream points at this tenant's own containers (suffixed __SLUG__)
# so the gateway can never route to another tenant's services, even though
# all tenants share the rb_audit_network bridge.
# =============================================================================

plugins:

  - name: prometheus
    config:
      per_consumer: false
      status_code_metrics: true
      latency_metrics: true
      bandwidth_metrics: true
      upstream_health_metrics: true

  # ---------------------------------------------------------------------------
  # CORS — this tenant's origin only.
  #
  # The frontend normally calls /api/v1 same-origin and the Nuxt server proxies
  # to this gateway, so CORS is not on the hot path. These origins only matter
  # for clients hitting __PROTO__://__API_DOMAIN__ directly (Postman, scripts,
  # a future mobile client). Never widen this to "*" — credentials: true makes
  # a wildcard origin both invalid and a cross-tenant leak.
  # ---------------------------------------------------------------------------
  - name: cors
    config:
      origins:
        - "__TENANT_ORIGIN__"

      methods:
        - GET
        - POST
        - PUT
        - PATCH
        - DELETE
        - OPTIONS

      headers:
        - Accept
        - Authorization
        - Cache-Control
        - Content-Type
        - Origin
        - X-Requested-With
        - X-CSRF-Token
        # Password step-up for sensitive actions (POST /api/v1/org-levels/changes/apply).
        # Request-only, so it is not in exposed_headers.
        - X-Step-Up-Token

      exposed_headers:
        - Content-Length
        - Content-Type
        - Authorization

      credentials: true

      max_age: 3600

  # ---------------------------------------------------------------------------
  # RATE LIMITING
  #
  # policy: local means the counter lives in this tenant's Kong worker, so each
  # tenant gets its own budget rather than sharing one pool.
  # ---------------------------------------------------------------------------
  - name: rate-limiting
    config:
      minute: 100
      hour: 5000
      policy: local
      limit_by: ip

  - name: bot-detection
    config:
      allow:
        - "googlebot"
        - "bingbot"
      deny:
        - "sqlmap"
        - "nikto"
        - "nmap"


services:

  # ===========================================================================
  # AUTH SERVICE
  # ===========================================================================

  - name: auth-service
    url: http://auth-service-__SLUG__:8001

    routes:

      - name: auth-routes-v1
        paths:
          - /api/v1/auth
          - /api/v1/users
          - /api/v1/roles
          - /api/v1/permissions
          - /api/v1/mfa
          - /api/v1/devices
          - /api/v1/confidentiality
          - /api/v1/system-logs
        strip_path: false

  # ---------------------------------------------------------------------------
  # LEGACY MFA
  # ---------------------------------------------------------------------------

  - name: auth-service-legacy-mfa
    url: http://auth-service-__SLUG__:8001/api/v1/mfa

    routes:

      - name: auth-route-legacy-mfa
        paths:
          - /api/mfa
        strip_path: true

  # ---------------------------------------------------------------------------
  # LEGACY DEVICES
  # ---------------------------------------------------------------------------

  - name: auth-service-legacy-devices
    url: http://auth-service-__SLUG__:8001/api/v1/devices

    routes:

      - name: auth-route-legacy-devices
        paths:
          - /api/devices
        strip_path: true

  # ===========================================================================
  # AUDIT SERVICE
  # ===========================================================================

  - name: audit-service
    url: http://audit-service-__SLUG__:8001

    routes:

      - name: audit-routes
        paths:

          # Audit Charter / Governance
          - /api/v1/audit-charters
          - /api/v1/audit-guidelines
          - /api/v1/audit-sops
          - /api/v1/audit-mandates

          # Audit Planning
          - /api/v1/audit-assignments
          - /api/v1/audit-activities
          - /api/v1/annual-audit-plans
          - /api/v1/activity-plans
          - /api/v1/strategic-plans
          - /api/v1/assignment-letters

          # Audit Execution
          - /api/v1/audit-executions
          - /api/v1/fieldwork
          - /api/v1/working-papers

          # Audit Results
          - /api/v1/audit-result-reports
          - /api/v1/auditee-surveys
          - /api/v1/executive-summaries
          - /api/v1/action-taken-reports

          # Internal Control (COSO 2013 component assessment)
          - /api/v1/ic-assessments

          # Documents
          - /api/v1/uploaded-plan-documents
          - /api/v1/uploaded-strategic-plan-documents
          - /api/v1/uploaded-annual-plans
          - /api/v1/uploaded-assignment-letters
          - /api/v1/uploaded-audit-result-reports
          - /api/v1/uploaded-executive-summaries
          - /api/v1/uploaded-executive-summary-reports
          - /api/v1/uploaded-consulting-documents
          - /api/v1/uploaded-performance-reports

          # Media
          - /api/v1/media
          - /uploads

          # Performance
          - /api/v1/performance

        strip_path: false

  # ===========================================================================
  # MASTER SERVICE
  # ===========================================================================

  - name: master-service
    url: http://master-service-__SLUG__:8002

    routes:

      - name: master-routes
        paths:

          # Organization
          - /api/v1/companies
          - /api/v1/business-units
          - /api/v1/departments
          - /api/v1/employees
          - /api/v1/job-roles
          - /api/v1/locations
          - /api/v1/regions

          # Reference data (provinces, regencies, countries)
          - /api/v1/reference

          # Quality Assurance
          - /api/v1/quality-assurance

          # Consulting
          - /api/v1/consulting-services

          # Corporate Strategy
          - /api/v1/vision-mission-goals

          # Data Sources
          - /api/v1/data-sources

          # Organisation structure (tenant mode, flexible org levels)
          - /api/v1/tenant-config
          - /api/v1/org-levels

          # Excel Data Import
          - /api/v1/master-imports

        strip_path: false

  # ===========================================================================
  # RISK SERVICE
  # ===========================================================================

  - name: risk-service
    url: http://risk-service-__SLUG__:8002

    routes:

      - name: risk-routes
        paths:

          # Risk Management
          - /api/v1/risks
          - /api/v1/mitigations
          - /api/v1/risk-factors

          # Audit Universe
          - /api/v1/audit-universe

          # Risk Appetite
          - /api/v1/risk-appetite

          # Risk & Control Matrix
          - /api/v1/rcm

          # Excel Data Import
          - /api/v1/risk-imports

        strip_path: false

  # ===========================================================================
  # ANALYTICS SERVICE
  # ===========================================================================

  - name: analytics-service
    url: http://analytics-service-__SLUG__:8084

    routes:

      - name: analytics-routes
        paths:
          - /api/analytics
        strip_path: false

  # ===========================================================================
  # PYTHON AI SERVICE
  #
  # Shared with the control-plane stack: the model server holds no tenant data,
  # it scores payloads passed in per request. Routed through this tenant's
  # gateway so rate limiting and bot detection still apply per tenant.
  # ===========================================================================

  - name: python-ai-service
    url: http://python-ai:8000

    routes:

      - name: python-ai-routes
        paths:
          - /api/python-ai
        strip_path: true
