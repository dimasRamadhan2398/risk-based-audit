"""
AuditSphere Data Hub — Background Pipeline Worker Daemon
Executes schema migrations on startup, continuously processes queued jobs,
streams data from client databases, runs set-based transforms, and handles health heartbeats.
"""
import os
import sys
import time
import signal
import socket
import json
import traceback
from sqlalchemy import text

from core.db import engine, cbs_engine
from core.migrations import run_migrations
from core.hardware import get_hardware_profile
from jobs.queue import pop_next_job, update_job_progress, complete_job, fail_job
from ingestion.introspect import introspect_schema
from ingestion.bronze_ddl import ensure_bronze_table
from ingestion.extractors import stream_extract_table
from ingestion.loader import stream_load_to_bronze
from ingestion.watermark import get_table_watermark, reset_table_watermark, commit_table_watermark
from services.etl_service import run_cbs_etl_pipeline
from services.caatt_engine import run_all_caatt_tests
from services.transform_service import (
    run_bronze_to_silver,
    run_silver_to_gold,
    transform_source_bronze_to_silver,
    transform_source_silver_to_gold,
    feed_ai_training_pool,
)
from transform.gold import project_external_silver_to_canonical_gold

RUNNING = True

def handle_shutdown(signum, frame):
    global RUNNING
    print(f"\n[Worker] Received shutdown signal ({signum}). Exiting gracefully...")
    RUNNING = False

signal.signal(signal.SIGINT, handle_shutdown)
signal.signal(signal.SIGTERM, handle_shutdown)

def execute_ingest_job(job: dict):
    """Execute streaming ingestion for one or multiple registered sources."""
    job_id = job["job_id"]
    payload = job.get("payload", {})
    source_ids = payload.get("source_ids", [])
    run_transform = payload.get("run_transform", True)

    hw = get_hardware_profile()
    chunk_size = hw["chunk_size"]

    total_records_overall = 0
    results_summary = []

    for sid in source_ids:
        # Handle built-in CBS Simulator pipeline cleanly
        if sid == "cbs_simulator":
            update_job_progress(job_id, {
                "current_source": "Core Banking Simulator",
                "source_id": sid,
                "status": "extracting_cbs"
            })
            etl_res = run_cbs_etl_pipeline(cbs_engine, engine)
            cbs_total = int(etl_res.get("total_records", 0) or 0)
            if run_transform:
                update_job_progress(job_id, {
                    "current_source": "Core Banking Simulator",
                    "source_id": sid,
                    "status": "transforming"
                })
                run_bronze_to_silver(engine)
                run_silver_to_gold(engine)
                try:
                    run_all_caatt_tests(engine, source_id="cbs_simulator")
                except Exception as caatt_err:
                    print(f"[Worker:CAATT] Notice on cbs_simulator CAATT execution: {caatt_err}")
            total_records_overall += cbs_total
            results_summary.append({
                "source_id": sid,
                "source_name": "Core Banking Simulator",
                "records": cbs_total,
                "tables": etl_res.get("tables", {}),
            })
            continue

        # Load source configuration
        with engine.connect() as conn:
            row = conn.execute(text(
                "SELECT * FROM bronze.registered_sources WHERE source_id = :sid"
            ), {"sid": sid}).fetchone()

        if not row:
            results_summary.append({"source_id": sid, "status": "error", "error": "Source not found"})
            continue

        src = dict(row._mapping)
        sname = src["name"]
        raw_mappings = src.get("data_mappings") or []
        mappings = json.loads(raw_mappings) if isinstance(raw_mappings, str) else raw_mappings
        active_mappings = [m for m in mappings if m.get("isActive")]

        update_job_progress(job_id, {
            "current_source": sname,
            "source_id": sid,
            "status": "introspecting"
        })

        # Schema introspection
        intro = introspect_schema(src)
        schema_tables = {t["tableName"]: t for t in intro.get("tables", [])}

        # Per-table explicit row limits (highest positive limit across mappings of the same table)
        source_max_rows = None
        try:
            raw_src_limit = src.get("max_rows_per_sync")
            if raw_src_limit is not None and int(raw_src_limit) > 0:
                source_max_rows = int(raw_src_limit)
        except (TypeError, ValueError):
            source_max_rows = None

        table_explicit_limits = {}
        for m in active_mappings:
            tname = m.get("tableName")
            if not tname:
                continue
            raw_lim = m.get("rowLimit") if m.get("rowLimit") is not None else m.get("row_limit")
            try:
                parsed_lim = int(raw_lim) if raw_lim is not None else 0
            except (TypeError, ValueError):
                parsed_lim = 0
            if parsed_lim > 0:
                table_explicit_limits[tname] = max(table_explicit_limits.get(tname, 0), parsed_lim)

        tables_to_ingest = []
        queued_table_names = set()
        if active_mappings:
            # When explicit mappings are configured, ingest ONLY those mapped tables with their
            # exact per-table row limits so unmapped tables never inflate pulled record counts.
            for m in active_mappings:
                tbl_name = m["tableName"]
                if tbl_name in queued_table_names:
                    continue
                queued_table_names.add(tbl_name)
                table_meta = schema_tables.get(tbl_name, {})
                tables_to_ingest.append({
                    "mapping": m,
                    "tableName": tbl_name,
                    "columns": [c["name"] for c in table_meta.get("columns", [])],
                    "primaryKeys": table_meta.get("primaryKeys", []),
                    "suggestedWm": table_meta.get("suggestedWatermarkColumn"),
                    "sourceRowCount": int(table_meta.get("rowCount", 0) or 0),
                    "maxRows": table_explicit_limits.get(tbl_name) or source_max_rows,
                })

            # Remove stale Silver/Gold rows belonging to tables no longer mapped for this source
            try:
                with engine.begin() as conn:
                    conn.execute(text("""
                        DELETE FROM silver.external_source_data
                        WHERE source_id = :sid AND NOT (table_name = ANY(:tbls));
                    """), {"sid": sid, "tbls": list(queued_table_names)})
                    conn.execute(text("""
                        DELETE FROM gold.fact_external_audit_data
                        WHERE source_id = :sid AND NOT (table_name = ANY(:tbls));
                    """), {"sid": sid, "tbls": list(queued_table_names)})
            except Exception as cleanup_err:
                print(f"[Worker] Notice cleaning unmapped tables for {sid}: {cleanup_err}")
        else:
            # No explicit mappings yet: safely cap initial discovery sync to the server tier recommendation
            fallback_cap = source_max_rows or int(hw.get("recommended_max_rows_per_table", 25000))
            for tbl in intro.get("tables", []):
                if len(tables_to_ingest) >= 25:
                    break
                tbl_name = tbl["tableName"]
                if tbl_name in queued_table_names:
                    continue
                queued_table_names.add(tbl_name)
                tables_to_ingest.append({
                    "mapping": {"tableName": tbl_name, "isActive": True, "targetScope": "audit_features"},
                    "tableName": tbl_name,
                    "columns": [c["name"] for c in tbl.get("columns", [])],
                    "primaryKeys": tbl.get("primaryKeys", []),
                    "suggestedWm": tbl.get("suggestedWatermarkColumn"),
                    "sourceRowCount": int(tbl.get("rowCount", 0) or 0),
                    "maxRows": fallback_cap,
                })

        source_records = 0
        synced_table_total = 0
        table_reports = {}
        table_details = {}

        # Check if Gold CAATT transactions already exist for this source (handles prior-synced Silver backfill)
        has_gold_for_source = False
        try:
            with engine.connect() as conn:
                has_gold_for_source = conn.execute(text(
                    "SELECT 1 FROM gold.fact_transactions WHERE source_id = :sid LIMIT 1"
                ), {"sid": sid}).fetchone() is not None
        except Exception:
            pass

        for item in tables_to_ingest:
            tbl_name = item["tableName"]
            cols = item["columns"]
            if not cols:
                continue

            mapping = item["mapping"]
            raw_wm_col = mapping.get("watermarkColumn")
            if raw_wm_col in (None, "", "__none__"):
                wm_col = None if raw_wm_col == "__none__" else item["suggestedWm"]
            else:
                wm_col = raw_wm_col
            pk_cols = item["primaryKeys"]
            source_row_count = int(item.get("sourceRowCount", 0) or 0)

            update_job_progress(job_id, {
                "current_source": sname,
                "current_table": tbl_name,
                "records_loaded": total_records_overall + source_records
            })

            # Ensure Bronze table with hypertable and immutability trigger
            target_bronze_table = ensure_bronze_table(sname, tbl_name, schema_tables.get(tbl_name, {}).get("columns", []))

            # Check current active Silver rows for this specific table
            current_silver_count = 0
            try:
                with engine.connect() as conn:
                    current_silver_count = int(conn.execute(text(
                        "SELECT COUNT(*) FROM silver.external_source_data WHERE source_id = :sid AND table_name = :tbl AND NOT is_deleted"
                    ), {"sid": sid, "tbl": tbl_name}).scalar() or 0)
            except Exception:
                current_silver_count = 0

            # Retrieve last watermark
            last_wm, last_pk = get_table_watermark(sid, target_bronze_table)

            effective_max_rows = item.get("maxRows")
            is_bounded = effective_max_rows is not None and int(effective_max_rows) > 0

            # When a per-table row limit is configured, always perform a bounded snapshot pull
            # (resetting watermark so we never pull 0 due to a previous full sync and never creep
            # past the limit on repeated syncs). Also reset watermark when switching from a
            # smaller bounded pull back to Full/Unlimited so missing rows are backfilled.
            needs_reset = is_bounded or (
                not is_bounded
                and last_wm is not None
                and source_row_count > 0
                and current_silver_count < source_row_count
            )
            if needs_reset:
                reset_table_watermark(sid, target_bronze_table)
                last_wm, last_pk = None, None

            # Stream extract & load (respecting custom per-table row limit)
            extractor = stream_extract_table(
                src=src,
                table_name=tbl_name,
                columns=cols,
                wm_col=wm_col,
                last_wm_val=last_wm,
                last_pk_val=last_pk,
                pk_cols=pk_cols,
                chunk_size=chunk_size,
                max_rows=effective_max_rows if is_bounded else None,
            )

            records_loaded, batch_ids = stream_load_to_bronze(
                source_id=sid,
                source_name=sname,
                target_bronze_table=target_bronze_table,
                column_names=cols,
                extractor_stream=extractor,
                wm_col=wm_col
            )

            if is_bounded:
                # Record exact bounded snapshot count in watermark table (never cumulative)
                commit_table_watermark(
                    sid,
                    target_bronze_table,
                    wm_col or "__bounded_limit__",
                    None,
                    None,
                    records_loaded,
                    replace_total=True,
                )

            source_records += records_loaded

            # Run set-based transformations; for bounded pulls, atomically replace Silver/Gold
            # for this table using strictly the freshly pulled batch_ids (Bronze stays immutable).
            has_silver_for_table = current_silver_count > 0
            if run_transform and (records_loaded > 0 or is_bounded or not has_silver_for_table or not has_gold_for_source):
                update_job_progress(job_id, {
                    "current_source": sname,
                    "current_table": tbl_name,
                    "status": "transforming"
                })
                if is_bounded:
                    transform_source_bronze_to_silver(
                        engine, sid, sname, tbl_name, mapping, None,
                        batch_ids=batch_ids, replace_existing=True
                    )
                    transform_source_silver_to_gold(
                        engine, sid, sname, tbl_name, mapping, replace_existing=True
                    )
                    feed_ai_training_pool(engine, sid, sname, tbl_name, mapping)
                elif records_loaded > 0 or not has_silver_for_table:
                    transform_source_bronze_to_silver(engine, sid, sname, tbl_name, mapping, None)
                    transform_source_silver_to_gold(engine, sid, sname, tbl_name, mapping)
                    feed_ai_training_pool(engine, sid, sname, tbl_name, mapping)
                else:
                    project_external_silver_to_canonical_gold(
                        engine, sid, sname, tbl_name,
                        canonical_entity=(mapping.get("canonicalEntity") or "")
                    )

            # Query exact active Silver count for this table after transformation
            table_silver_after = records_loaded
            try:
                with engine.connect() as conn:
                    table_silver_after = int(conn.execute(text(
                        "SELECT COUNT(*) FROM silver.external_source_data WHERE source_id = :sid AND table_name = :tbl AND NOT is_deleted"
                    ), {"sid": sid, "tbl": tbl_name}).scalar() or 0)
            except Exception:
                pass

            table_effective_count = records_loaded if is_bounded else (table_silver_after or records_loaded)
            synced_table_total += table_effective_count
            table_reports[tbl_name] = table_effective_count
            table_details[tbl_name] = {
                "pulled_rows": records_loaded,
                "synced_rows": table_silver_after,
                "row_limit": int(effective_max_rows) if is_bounded else 0,
                "source_total_rows": source_row_count,
            }

        effective_records = synced_table_total

        # Automatically execute CAATT Engine tests for this connected source
        caatt_error = None
        if run_transform:
            update_job_progress(job_id, {
                "current_source": sname,
                "source_id": sid,
                "status": "running_caatt",
                "records_loaded": total_records_overall + effective_records,
                "records_processed": total_records_overall + effective_records,
            })
            try:
                caatt_summary = run_all_caatt_tests(engine, source_id=sid)
                print(f"[Worker:CAATT] Automated CAATT execution completed for '{sname}' ({sid}): {caatt_summary}")
            except Exception as caatt_err:
                caatt_error = str(caatt_err)
                print(f"[Worker:CAATT] Error executing CAATT for {sid}: {caatt_err}")
                traceback.print_exc()

        total_records_overall += effective_records

        # Update source synced status with exact active synced record count
        with engine.connect() as conn:
            conn.execute(text("""
                UPDATE bronze.registered_sources 
                SET status = 'synced', last_sync_at = NOW(), records_synced = :eff_count, updated_at = NOW()
                WHERE source_id = :sid;
            """), {"eff_count": effective_records, "sid": sid})
            conn.commit()

        results_summary.append({
            "source_id": sid,
            "source_name": sname,
            "records": effective_records,
            "new_records": source_records,
            "tables": table_reports,
            "table_details": table_details,
            "caatt_error": caatt_error,
        })

    complete_job(job_id, {
        "status": "success",
        "total_records": total_records_overall,
        "records_processed": total_records_overall,
        "sources": results_summary,
        "caatt_errors": [r for r in results_summary if r.get("caatt_error")],
    })

def check_and_enqueue_scheduled_sources():
    """
    Checks registered sources and enqueues ingestion jobs based on sync_schedule:
    - 'Real-time (CDC)': interval >= 30 seconds
    - 'Every 15 mins': interval >= 15 minutes (900s)
    - 'Hourly': interval >= 1 hour (3600s)
    - 'Daily': interval >= 24 hours (86400s)
    - 'Manual Only': never auto-enqueued
    """
    try:
        with engine.connect() as conn:
            rows = conn.execute(text("""
                SELECT s.source_id, s.name, s.sync_schedule, s.last_sync_at,
                       EXTRACT(EPOCH FROM (NOW() - COALESCE(s.last_sync_at, '1970-01-01'::timestamptz))) AS elapsed_seconds
                FROM bronze.registered_sources s
                WHERE s.sync_schedule IS NOT NULL AND s.sync_schedule != 'Manual Only';
            """)).fetchall()

            for r in rows:
                sched = (r.sync_schedule or "").strip()
                elapsed = r.elapsed_seconds if r.elapsed_seconds is not None else 999999
                
                is_due = False
                if sched == 'Real-time (CDC)' and elapsed >= 30:
                    is_due = True
                elif sched == 'Every 15 mins' and elapsed >= 900:
                    is_due = True
                elif sched == 'Hourly' and elapsed >= 3600:
                    is_due = True
                elif sched == 'Daily' and elapsed >= 86400:
                    is_due = True

                if is_due:
                    active = conn.execute(text("""
                        SELECT 1 FROM ops.jobs 
                        WHERE (source_id = :sid OR payload->'source_ids' ? :sid) AND status IN ('queued', 'running')
                        LIMIT 1;
                    """), {"sid": r.source_id}).fetchone()

                    if not active:
                        from jobs.queue import enqueue_job
                        enqueue_job(
                            job_type="ingest",
                            source_id=r.source_id,
                            source_name=r.name,
                            payload={"source_ids": [r.source_id], "run_transform": True},
                            priority=5 if sched == 'Real-time (CDC)' else 10
                        )
                        print(f"[Worker:Scheduler] Auto-enqueued ingest job for source '{r.name}' (Schedule: {sched})")
    except Exception:
        pass

def main_loop():
    worker_id = f"{socket.gethostname()}_{os.getpid()}"
    print(f"[Worker] Starting Data Hub Worker (ID: {worker_id})...")

    # Step 1: Run pending database migrations
    try:
        run_migrations(engine)
    except Exception as e:
        print(f"[Worker] Warning: Startup migrations failed: {e}")

    hw = get_hardware_profile()
    print(f"[Worker] Active Hardware Profile: {hw['profile']} (Chunk Size: {hw['chunk_size']:,} rows)")

    last_sched_check = 0.0

    while RUNNING:
        try:
            # Check scheduled sources every 10 seconds
            now = time.time()
            if now - last_sched_check >= 10.0:
                check_and_enqueue_scheduled_sources()
                last_sched_check = now

            job = pop_next_job(worker_id)
            if not job:
                time.sleep(1)
                continue

            print(f"[Worker] Processing job {job['job_id']} (Type: {job['job_type']}, Priority: {job['priority']})...")

            if job["job_type"] == "ingest":
                execute_ingest_job(job)
            else:
                print(f"[Worker] Unknown job type: {job['job_type']}")
                complete_job(job["job_id"], {"status": "unsupported_job_type"})

            print(f"[Worker] Completed job {job['job_id']}.")

        except Exception as e:
            tb = traceback.format_exc()
            print(f"[Worker] Error processing job: {e}\n{tb}")
            if 'job' in locals() and job:
                fail_job(job["job_id"], str(e))
            time.sleep(2)

    print("[Worker] Daemon stopped.")

if __name__ == "__main__":
    main_loop()
