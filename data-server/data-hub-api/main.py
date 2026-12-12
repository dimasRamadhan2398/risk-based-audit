"""
AuditSphere Data Hub API — Main Application
FastAPI REST gateway for Data Lake ingest, serve, sync, and pipeline management.
"""
import os
import threading
from contextlib import asynccontextmanager

from fastapi import FastAPI, Depends, HTTPException, Security
from fastapi.security import APIKeyHeader
from fastapi.middleware.cors import CORSMiddleware
from fastapi.middleware.gzip import GZipMiddleware
from sqlalchemy import text
from sqlalchemy.orm import sessionmaker

from core.db import engine, cbs_engine, SSL_MODES
from core.hardware import get_hardware_profile
from core.migrations import run_migrations

API_KEY = os.getenv("API_KEY", "dev-api-key")

SessionLocal = sessionmaker(bind=engine)
CBSSessionLocal = sessionmaker(bind=cbs_engine)


def get_db():
    db = SessionLocal()
    try:
        yield db
    finally:
        db.close()


def get_cbs_db():
    db = CBSSessionLocal()
    try:
        yield db
    finally:
        db.close()


# ─── API Key Security ────────────────────────────────────────────────────────
api_key_header = APIKeyHeader(name="X-API-Key", auto_error=False)


async def verify_api_key(api_key: str = Security(api_key_header)):
    """Verify API key for inter-service authentication."""
    if api_key is None or api_key != API_KEY:
        raise HTTPException(status_code=401, detail="Invalid or missing API key")
    return api_key


# ─── Lifespan ────────────────────────────────────────────────────────────────
@asynccontextmanager
async def lifespan(app: FastAPI):
    # Startup: verify database connections and run migrations
    try:
        with engine.connect() as conn:
            conn.execute(text("SELECT 1"))
        print("[DataHub] ✓ Data Lake DB connected")
        
        # Apply pending schema migrations
        try:
            run_migrations(engine)
        except Exception as mig_err:
            print(f"[DataHub] Warning: Migration runner notice: {mig_err}")

    except Exception as e:
        print(f"[DataHub] ✗ Data Lake DB connection failed: {e}")

    try:
        with cbs_engine.connect() as conn:
            conn.execute(text("SELECT 1"))
        print("[DataHub] ✓ CBS Simulator DB connected")
    except Exception as e:
        print(f"[DataHub] ✗ CBS Simulator DB connection failed: {e}")

    # Background warm-up: if registered sources / CBS Simulator have transactions without CAATT results,
    # compute real CAATT metrics on startup without delaying HTTP readiness.
    def _bootstrap_caatt_if_empty():
        try:
            from services.caatt_engine import run_all_caatt_tests
            with engine.connect() as conn:
                missing_sources = [
                    r[0]
                    for r in conn.execute(text("""
                        SELECT DISTINCT t.source_id
                        FROM gold.fact_transactions t
                        WHERE NOT EXISTS (
                            SELECT 1 FROM gold.caatt_benford_results b
                            WHERE b.source_id = t.source_id
                              AND b.details IS NOT NULL
                              AND b.details != '{}'::jsonb
                        )
                    """)).fetchall()
                ]
            for sid in missing_sources:
                print(f"[DataHub:Startup] Generating missing CAATT analytics for source '{sid}'...")
                run_all_caatt_tests(engine, source_id=sid)
        except Exception as boot_err:
            print(f"[DataHub:Startup] CAATT bootstrap notice: {boot_err}")

    threading.Thread(target=_bootstrap_caatt_if_empty, daemon=True).start()

    yield
    # Shutdown
    engine.dispose()
    cbs_engine.dispose()


# ─── App ─────────────────────────────────────────────────────────────────────
app = FastAPI(
    title="AuditSphere Data Hub API",
    description="High-throughput REST gateway for Data Lake ingest, serve, sync, and pipeline management",
    version="2.0.0",
    lifespan=lifespan,
)

app.add_middleware(
    CORSMiddleware,
    allow_origins=["*"],
    allow_credentials=True,
    allow_methods=["*"],
    allow_headers=["*"],
)

app.add_middleware(GZipMiddleware, minimum_size=1000)

# ─── Import Routers ─────────────────────────────────────────────────────────
from routers import ingest, serve, sync, pipeline, caatt, sources, mapping

app.include_router(ingest.router, prefix="/api/v1/ingest", tags=["Ingest"], dependencies=[Depends(verify_api_key)])
app.include_router(serve.router, prefix="/api/v1/gold", tags=["Serve Gold Zone"], dependencies=[Depends(verify_api_key)])
app.include_router(sync.router, prefix="/api/v1/sync", tags=["Master Data Sync"], dependencies=[Depends(verify_api_key)])
app.include_router(pipeline.router, prefix="/api/v1/pipeline", tags=["ETL Pipeline"], dependencies=[Depends(verify_api_key)])
app.include_router(caatt.router, prefix="/api/v1/caatt", tags=["CAATT Analytics"], dependencies=[Depends(verify_api_key)])
app.include_router(sources.router, prefix="/api/v1/sources", tags=["Data Sources"], dependencies=[Depends(verify_api_key)])
app.include_router(mapping.router, prefix="/api/v1/mapping", tags=["Canonical Mapping"], dependencies=[Depends(verify_api_key)])


# ─── Health (no auth) ───────────────────────────────────────────────────────
@app.get("/health")
def health():
    """Health check — no API key required."""
    db_ok = False
    cbs_ok = False
    try:
        with engine.connect() as conn:
            conn.execute(text("SELECT 1"))
            db_ok = True
    except Exception:
        pass
    try:
        with cbs_engine.connect() as conn:
            conn.execute(text("SELECT 1"))
            cbs_ok = True
    except Exception:
        pass

    schemas = []
    if db_ok:
        try:
            with engine.connect() as conn:
                result = conn.execute(text("SELECT schema_name FROM information_schema.schemata WHERE schema_name IN ('bronze','silver','gold','ops')"))
                schemas = [r[0] for r in result]
        except Exception:
            pass

    hw = get_hardware_profile()
    return {
        "status": "ok" if db_ok else "degraded",
        "service": "auditsphere-data-hub-api",
        "database": {"datalake": db_ok, "cbs_simulator": cbs_ok},
        "schemas": schemas,
        # Capability signal (additive): lets master-service verify this Data Hub
        # understands per-source ssl_mode before relying on verify-ca/verify-full.
        "features": ["ssl_mode", "row_limit", "server_capacity"],
        "ssl_modes": list(SSL_MODES),
        "hardware_profile": hw["profile"],
    }
