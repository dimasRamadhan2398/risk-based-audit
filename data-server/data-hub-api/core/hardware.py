"""
AuditSphere Data Hub — Hardware Adaptor & Server Tier Capacity Recommendations
Detects available memory & CPU cores to dynamically adjust ingestion chunk size,
concurrency, and recommended/safe data pull limits per server tier.
"""
import os
from typing import Any, Dict, List, Optional


def _base_tier_definitions() -> Dict[str, Dict[str, Any]]:
    default_timeout = int(os.getenv("CLIENT_DB_STATEMENT_TIMEOUT", 60000))
    return {
        "starter": {
            "profile": "starter",
            "tier_id": "starter",
            "tier_label": "Tier 1",
            "ram_spec": "≤ 4 GB RAM",
            "cpu_spec": "1–2 vCPU",
            "storage_spec": "40–80 GB SSD",
            "description": "Cocok untuk pengembangan lokal, pengujian awal, atau dataset skala kecil.",
            "chunk_size": int(os.getenv("INGEST_CHUNK_ROWS", 10000)),
            "max_parallel_tables": 1,
            "max_connections_per_source": 1,
            "sample_size_ai": 50000,
            "statement_timeout_ms": default_timeout,
            "recommended_max_rows_per_table": 5000,
            "safe_max_rows_per_table": 20000,
            "recommended_total_rows_per_sync": 25000,
            "safe_max_total_rows_per_sync": 50000,
            "recommended_preview_limit": 100,
            "max_preview_limit": 500,
        },
        "demo": {
            "profile": "demo",
            "tier_id": "demo",
            "tier_label": "Tier 2",
            "ram_spec": "8 GB RAM",
            "cpu_spec": "2–4 vCPU",
            "storage_spec": "100 GB NVMe SSD",
            "description": "Standar VPS demo/evaluasi dengan keseimbangan performa UI, Data Hub, dan AI.",
            "chunk_size": int(os.getenv("INGEST_CHUNK_ROWS", 50000)),
            "max_parallel_tables": 1,
            "max_connections_per_source": 2,
            "sample_size_ai": 200000,
            "statement_timeout_ms": default_timeout,
            "recommended_max_rows_per_table": 25000,
            "safe_max_rows_per_table": 100000,
            "recommended_total_rows_per_sync": 100000,
            "safe_max_total_rows_per_sync": 250000,
            "recommended_preview_limit": 250,
            "max_preview_limit": 1000,
        },
        "standard": {
            "profile": "standard",
            "tier_id": "standard",
            "tier_label": "Tier 3",
            "ram_spec": "16–32 GB RAM",
            "cpu_spec": "4–8 vCPU",
            "storage_spec": "250–500 GB NVMe SSD",
            "description": "Untuk lingkungan staging atau produksi skala menengah dengan multi-database.",
            "chunk_size": int(os.getenv("INGEST_CHUNK_ROWS", 75000)),
            "max_parallel_tables": 2,
            "max_connections_per_source": 3,
            "sample_size_ai": 500000,
            "statement_timeout_ms": default_timeout,
            "recommended_max_rows_per_table": 100000,
            "safe_max_rows_per_table": 500000,
            "recommended_total_rows_per_sync": 500000,
            "safe_max_total_rows_per_sync": 1500000,
            "recommended_preview_limit": 500,
            "max_preview_limit": 2500,
        },
        "prod": {
            "profile": "prod",
            "tier_id": "prod",
            "tier_label": "Tier 4",
            "ram_spec": "64–128 GB RAM",
            "cpu_spec": "16–32 vCPU",
            "storage_spec": "1–2 TB Enterprise NVMe",
            "description": "Server produksi klien skala besar (1 TB+, 50+ pengguna bersamaan, multi-database).",
            "chunk_size": int(os.getenv("INGEST_CHUNK_ROWS", 100000)),
            "max_parallel_tables": 3,
            "max_connections_per_source": 4,
            "sample_size_ai": 1000000,
            "statement_timeout_ms": default_timeout,
            "recommended_max_rows_per_table": 500000,
            "safe_max_rows_per_table": 2000000,
            "recommended_total_rows_per_sync": 2000000,
            "safe_max_total_rows_per_sync": 5000000,
            "recommended_preview_limit": 1000,
            "max_preview_limit": 5000,
        },
    }


def _detect_system_memory_mb() -> Optional[int]:
    try:
        if os.path.exists("/proc/meminfo"):
            with open("/proc/meminfo", "r") as f:
                for line in f:
                    if line.startswith("MemTotal:"):
                        mem_kb = int(line.split()[1])
                        return mem_kb // 1024
    except Exception:
        pass
    return None


def get_all_server_tiers() -> List[Dict[str, Any]]:
    tiers = _base_tier_definitions()
    return [tiers["starter"], tiers["demo"], tiers["standard"], tiers["prod"]]


def get_hardware_profile() -> Dict[str, Any]:
    profile_env = os.getenv("HARDWARE_PROFILE", "auto").strip().lower()
    tiers = _base_tier_definitions()
    mem_mb = _detect_system_memory_mb()
    cpu_cores = os.cpu_count() or 2

    auto_detected = False
    if profile_env in tiers:
        selected = dict(tiers[profile_env])
    else:
        auto_detected = True
        if mem_mb is not None:
            if mem_mb > 32768:  # > 32 GB RAM
                selected = dict(tiers["prod"])
            elif mem_mb >= 14336:  # 14-32 GB RAM
                selected = dict(tiers["standard"])
            elif mem_mb >= 5120:  # 5-14 GB RAM
                selected = dict(tiers["demo"])
            else:
                selected = dict(tiers["starter"])
        else:
            selected = dict(tiers["demo"])

    selected["detected_ram_gb"] = round(mem_mb / 1024.0, 1) if mem_mb is not None else None
    selected["detected_cpu_cores"] = cpu_cores
    selected["auto_detected"] = auto_detected
    return selected


def get_server_capacity_summary() -> Dict[str, Any]:
    active = get_hardware_profile()
    return {
        "active_tier": active,
        "tiers": get_all_server_tiers(),
    }
