"""
AuditSphere Data Hub — Streaming Extractors
Extracts data from client databases in streaming chunks under strict Read-Only and timeout constraints.
"""
from typing import Generator, List, Dict, Any, Tuple, Optional
from core.db import get_read_only_client_conn
from core.identifiers import quote_identifier, quote_table_name

def stream_extract_table(
    src: dict,
    table_name: str,
    columns: List[str],
    wm_col: Optional[str] = None,
    last_wm_val: Optional[str] = None,
    last_pk_val: Optional[str] = None,
    pk_cols: Optional[List[str]] = None,
    chunk_size: int = 50000,
    max_rows: Optional[int] = None
) -> Generator[Tuple[List[Tuple], Optional[str], Optional[str]], None, None]:
    """
    Stream chunks of rows from client database.
    When `max_rows` (> 0) is provided, restricts both the SQL query (`LIMIT`)
    and total yielded rows so client DB I/O and Data Hub memory remain bounded.
    Yields: (rows_chunk, max_wm_val_in_chunk, max_pk_val_in_chunk)
    """
    quoted_cols = ", ".join(quote_identifier(c) for c in columns)
    quoted_tbl = quote_identifier(table_name)

    where_clauses = []
    params = []

    # Keyset watermark filter
    pk_col = pk_cols[0] if pk_cols else columns[0]
    if wm_col and last_wm_val:
        if pk_col and last_pk_val:
            where_clauses.append(
                f"({quote_identifier(wm_col)} > %s OR ({quote_identifier(wm_col)} = %s AND {quote_identifier(pk_col)} > %s))"
            )
            params.extend([last_wm_val, last_wm_val, last_pk_val])
        else:
            where_clauses.append(f"{quote_identifier(wm_col)} > %s")
            params.append(last_wm_val)

    effective_max_rows: Optional[int] = None
    if max_rows is not None:
        try:
            parsed = int(max_rows)
            if parsed > 0:
                effective_max_rows = parsed
        except (TypeError, ValueError):
            effective_max_rows = None

    where_sql = f"WHERE {' AND '.join(where_clauses)}" if where_clauses else ""
    order_sql = f"ORDER BY {quote_identifier(wm_col)} ASC, {quote_identifier(pk_col)} ASC" if wm_col else ""
    limit_sql = ""
    if effective_max_rows is not None:
        limit_sql = "LIMIT %s"
        params.append(effective_max_rows)

    query = f"SELECT {quoted_cols} FROM {quoted_tbl} {where_sql} {order_sql} {limit_sql};"

    wm_idx = columns.index(wm_col) if wm_col and wm_col in columns else None
    pk_idx = columns.index(pk_col) if pk_col and pk_col in columns else 0

    rows_yielded = 0

    with get_read_only_client_conn(src) as conn:
        with conn.transaction():
            with conn.cursor(name="auditsphere_stream_cursor") as cur:
                fetch_chunk = min(chunk_size, effective_max_rows) if effective_max_rows is not None else chunk_size
                cur.itersize = max(1, fetch_chunk)
                cur.execute(query, params)

                while True:
                    if effective_max_rows is not None:
                        remaining = effective_max_rows - rows_yielded
                        if remaining <= 0:
                            break
                        batch_size = min(chunk_size, remaining)
                    else:
                        batch_size = chunk_size

                    rows = cur.fetchmany(batch_size)
                    if not rows:
                        break

                    if effective_max_rows is not None and len(rows) > (effective_max_rows - rows_yielded):
                        rows = rows[: effective_max_rows - rows_yielded]

                    rows_yielded += len(rows)
                    max_wm = str(rows[-1][wm_idx]) if wm_idx is not None and rows[-1][wm_idx] is not None else None
                    max_pk = str(rows[-1][pk_idx]) if pk_idx is not None and rows[-1][pk_idx] is not None else None

                    yield rows, max_wm, max_pk
